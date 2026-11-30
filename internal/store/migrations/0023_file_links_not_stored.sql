-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2, DATA4: the database no longer holds what downloads a file.
--
-- A file's id was in clear in attachments.id and in its message's
-- attachment, and it is the whole of the right to GET /file/<id>, which
-- takes no sign-in: a database-only backup let its holder download every
-- file still on the server. Now the database holds the file's key, the hex
-- SHA-256 of its id (store.FileKey; skirl_file_key is that function,
-- registered by the store), and the id itself, the file's link, is only
-- the name of the file in the attachments directory. The server finds a
-- key's link there, so every link already sent (in notifications, in ntfy
-- clients' caches, in messages) keeps working, and replays carry the same
-- URLs as before.
--
-- A key is 64 characters and an id 32, so a value already keyed is left as
-- it is and the migration can run again.

UPDATE attachments SET id = skirl_file_key(id) WHERE length(id) <> 64;

UPDATE messages SET attachment = json_set(attachment, '$.file', skirl_file_key(json_extract(attachment, '$.file')))
WHERE attachment <> '' AND json_valid(attachment)
  AND json_type(attachment, '$.file') = 'text' AND length(json_extract(attachment, '$.file')) <> 64;
