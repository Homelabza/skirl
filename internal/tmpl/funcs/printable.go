// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"context"
	"errors"
	"reflect"
)

// Bounds of CheckPrintable. They are ntfy's: a body is at most 128 KB and real
// webhook payloads nest far less than 100 levels deep.
const (
	printableDepth  = 100        // deepest nesting of a printed value
	printableBudget = 256 * 1024 // one unit per value visited, plus the bytes of each string
	printableScalar = 24         // charge for a number or bool: about its longest %v form
)

var (
	errCyclic   = errors.New("value references itself")
	errTooDeep  = errors.New("value is nested too deeply")
	errTooLarge = errors.New("value is too large")
)

// CheckPrintable returns an error if any of the values references itself, is
// nested more than 100 levels deep, or would expand past about 256 KiB when
// printed with fmt or encoded as JSON.
//
// Templates can mutate dicts in place (set), so they can build a value that
// contains itself, which fmt would print forever, or one that holds the same
// large value many times, which fmt and encoding/json expand in full.
// CheckPrintable walks the values as those printers would, without printing:
// a shared value is visited, and charged, once per reference, and only a value
// on the current path counts as a cycle. The budget is shared by all values.
func CheckPrintable(values ...any) error {
	_, err := (*Meter)(nil).printable(values...)
	return err
}

// Printable is CheckPrintable under a render's meter: it also checks the
// deadline as it walks (the template engine's PrintCheck), and gives the
// context's error once the time is up.
func Printable(m *Meter, values ...any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(error)
			if !ok || !errors.Is(e, context.DeadlineExceeded) && !errors.Is(e, context.Canceled) {
				panic(r)
			}
			err = e
		}
	}()
	_, err = m.printable(values...)
	return err
}

// printable is CheckPrintable, and gives how much of its budget the values
// used: printed with %v, they are at most about three times that long
// (brackets and spaces around each value), encoded as JSON six times (a
// byte of a text can be <).
func (m *Meter) printable(values ...any) (int, error) {
	c := printChecker{m: m, budget: printableBudget, onPath: map[pathEntry]bool{}}
	for _, v := range values {
		if err := c.visit(reflect.ValueOf(v), 0); err != nil {
			return 0, err
		}
	}
	return printableBudget - c.budget, nil
}

// pathEntry identifies a map, slice or pointer being visited. Slices sharing
// an array differ in length, so the length is part of the identity.
type pathEntry struct {
	kind reflect.Kind
	addr uintptr
	n    int
}

type printChecker struct {
	m      *Meter
	budget int
	visits int
	onPath map[pathEntry]bool
}

// charge takes n from the budget.
func (c *printChecker) charge(n int) error {
	c.budget -= n
	if c.budget < 0 {
		return errTooLarge
	}
	return nil
}

func (c *printChecker) visit(v reflect.Value, depth int) error {
	// An element of []any or map[string]any is an interface: look through it
	// for free.
	for v.Kind() == reflect.Interface && !v.IsNil() {
		v = v.Elem()
	}
	if depth > printableDepth {
		return errTooDeep
	}
	if c.visits++; c.visits&1023 == 0 {
		c.m.check()
	}
	if err := c.charge(1); err != nil {
		return err
	}
	switch k := v.Kind(); k {
	case reflect.String:
		return c.charge(v.Len())
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return c.charge(printableScalar)
	case reflect.Array, reflect.Struct:
		return c.visitInside(v, depth)
	case reflect.Map, reflect.Slice, reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		e := pathEntry{kind: k, addr: v.Pointer()}
		if k == reflect.Slice {
			e.n = v.Len()
		}
		if c.onPath[e] {
			return errCyclic
		}
		c.onPath[e] = true
		err := c.visitInside(v, depth)
		delete(c.onPath, e)
		return err
	}
	return nil
}

// visitInside visits what v holds, one level deeper.
func (c *printChecker) visitInside(v reflect.Value, depth int) error {
	depth++
	switch v.Kind() {
	case reflect.Pointer:
		return c.visit(v.Elem(), depth)
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if err := c.visit(it.Key(), depth); err != nil {
				return err
			}
			if err := c.visit(it.Value(), depth); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if err := c.visit(v.Index(i), depth); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if err := c.visit(v.Field(i), depth); err != nil {
				return err
			}
		}
	}
	return nil
}
