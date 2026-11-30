-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2, AUTH2: the default list of trusted proxies is now this machine
-- only (127.0.0.0/8 and ::1). Before 1.0.0-test.12 it was this machine and
-- every private network, so any machine on the LAN or the proxy's Docker
-- network could choose the address it is counted as.
--
-- An install set up before then that never stored a list of its own was
-- using that old default, and may depend on it: proxy mode on through
-- SKIRL_BEHIND_PROXY, with the proxy in a container or elsewhere on the
-- network. It keeps the list it had, stored now, so nothing changes on
-- upgrade; Diagnostics warns while the list covers every private network
-- and offers the proxy it sees instead (docs/help/diagnostics.md). A list
-- given with --trusted-proxies or SKIRL_TRUSTED_PROXIES still wins over
-- the stored one. A new install, or one nobody has an account on yet, gets
-- the new default. Safe to run again: it only adds a missing row.

INSERT INTO settings (workspace_id, key, value)
SELECT w.id, 'proxy.trusted', '127.0.0.0/8,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7'
FROM workspaces w
WHERE EXISTS (SELECT 1 FROM users u WHERE u.workspace_id = w.id)
  AND NOT EXISTS (SELECT 1 FROM settings s WHERE s.workspace_id = w.id AND s.key = 'proxy.trusted');
