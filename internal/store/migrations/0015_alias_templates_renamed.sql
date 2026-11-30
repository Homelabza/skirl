-- SPDX-License-Identifier: AGPL-3.0-only
-- T4, item 4: auto and forgejo always mean the built-ins generic and gitea
-- (T3, D10), so a template saved under one of those names before then
-- could no longer be reached. Each is renamed to <name>-saved, or
-- <name>-saved-2, -3 and so on, the first a template of that workspace
-- does not have; every other column is kept as it was.
--
-- Each rename is noted in settings, templates.renamed.<old name> = <new
-- name>: Admin -> Templates shows it until an admin dismisses it (which
-- deletes the row), and the start that ran this migration logs it
-- (store.logTemplateRenames).

WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000),
candidate (workspace_id, old, new, i) AS (
    SELECT t.workspace_id, t.name, t.name || '-saved' || CASE WHEN n.i = 1 THEN '' ELSE '-' || n.i END, n.i
    FROM templates t, n
    WHERE t.name IN ('auto', 'forgejo')
)
INSERT INTO settings (workspace_id, key, value)
SELECT t.workspace_id, 'templates.renamed.' || t.name,
    (SELECT c.new FROM candidate c
     WHERE c.workspace_id = t.workspace_id AND c.old = t.name
       AND NOT EXISTS (SELECT 1 FROM templates x WHERE x.workspace_id = c.workspace_id AND x.name = c.new)
     ORDER BY c.i LIMIT 1)
FROM templates t
WHERE t.name IN ('auto', 'forgejo');

UPDATE templates SET name = (
    SELECT s.value FROM settings s
    WHERE s.workspace_id = templates.workspace_id AND s.key = 'templates.renamed.' || templates.name
)
WHERE name IN ('auto', 'forgejo');
