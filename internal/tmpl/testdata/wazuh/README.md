# Real Wazuh alerts

Alerts from a running Wazuh manager, for the wazuh template's tests
(docs/specs/T1b.md, section 3; `internal/tmpl/corpus_test.go`). Each file is
`{tool, kind, source, retrieved, note, content_type, body}`; `body` is one
alert object copied unchanged from `/var/ossec/logs/alerts/alerts.json`, and
`note` says how it was triggered.

- Manager: wazuh-manager 4.14.11-1 (arm64), from Wazuh's apt repository
  (`https://packages.wazuh.com/4.x/apt/ stable main`), alone in a disposable
  `ubuntu:24.04` container (hostname `wazuh-research`), started with
  `/var/ossec/bin/wazuh-control start`, on 2026-11-27.
- No agents: every alert is the manager's own (`agent.id` "000", no
  `agent.ip`).
- The test lines use the made-up host `web01` and documentation addresses
  (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24).
- For the run, ossec.conf gained (as an extra `<ossec_config>` block at its
  end): `/var/log/skirl-test.log` and `/var/log/nginx/access.log` read as
  syslog, and real-time file integrity monitoring with `report_changes` of
  `/srv/skirl-fim`. `/var/log/dpkg.log` and
  `/var/ossec/logs/active-responses.log` are read by the installed
  configuration.
- Not produced: a vulnerability detection alert (the scanner had not
  finished downloading its feed), and sshd's brute force with unknown users
  (rule 5712; each line matched 5710).
