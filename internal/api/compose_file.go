// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
)

// The web app's "Attach a file" (docs/specs/M6b.md, section 1): POST
// /api/v1/messages as multipart/form-data, the composer's fields first and
// one part named "file" last. The fields are checked, and the right to
// send, before a byte of the file is stored; then it takes the same
// publish path as everything else.

const (
	maxFormFields    = 32
	maxFormFieldSize = 8 << 10
)

func isMultipart(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "multipart/form-data"
}

func (h *Handler) composeWithFile(w http.ResponseWriter, r *http.Request, c caller) {
	if h.attach != nil {
		r.Body = http.MaxBytesReader(w, r.Body, h.attach.Limits().FileSizeLimit+maxFormFields*maxFormFieldSize)
	}
	mr, err := r.MultipartReader()
	if err != nil {
		h.fail(w, r, errParamInvalid.with("multipart body"))
		return
	}
	var in composeRequest
	for n := 0; ; n++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break // no file: a plain message
		}
		if cut := bodyCut(err); cut != nil {
			h.fail(w, r, cut)
			return
		}
		if err != nil || n >= maxFormFields {
			h.fail(w, r, errParamInvalid.with("multipart body"))
			return
		}
		if part.FormName() == "file" {
			h.composeFile(w, r, c, in, part)
			return
		}
		v, err := io.ReadAll(io.LimitReader(part, maxFormFieldSize+1))
		if err != nil || len(v) > maxFormFieldSize {
			h.fail(w, r, errParamInvalid.with(part.FormName()))
			return
		}
		if err := setFormField(&in, part.FormName(), string(v)); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	pr, t, exists, err := h.composeRequest(r, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.composed(w, r, c, pr, t, exists)
}

// composeFile stores the file of a composed message, then sends it.
func (h *Handler) composeFile(w http.ResponseWriter, r *http.Request, c caller, in composeRequest, file *multipart.Part) {
	pr, t, exists, err := h.composeRequest(r, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := pr.validate(); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.resolveDelay(pr); err != nil {
		h.fail(w, r, err)
		return
	}
	if pr.filename == "" {
		pr.filename = in.Filename
	}
	if pr.filename == "" {
		pr.filename = file.FileName()
	}
	if err := h.upload(r.Context(), c, pr, file); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			err = errAttachmentTooLarge
		}
		h.fail(w, r, err)
		return
	}
	h.composed(w, r, c, pr, t, exists)
}

// setFormField reads one composer field.
func setFormField(in *composeRequest, name, v string) error {
	switch name {
	case "topic":
		in.Topic = v
	case "title":
		in.Title = v
	case "message":
		in.Message = v
	case "filename":
		in.Filename = v
	case "delay":
		in.Delay = v
	case "priority":
		if v == "" {
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return errPriorityInvalid
		}
		in.Priority = n
	case "tags":
		in.Tags = append(in.Tags, strings.Split(v, ",")...)
	case "markdown":
		in.Markdown = v == "true" || v == "1"
	default:
		return errParamInvalid.with(name)
	}
	return nil
}
