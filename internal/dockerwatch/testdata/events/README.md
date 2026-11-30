# Recorded Docker events

What real daemons sent on `GET /events` for the cases of
docs/specs/T1c.md, section 2; `rules_test.go` replays them.

- `cases-api1.55.jsonl` and `cases-api1.41.jsonl`: Docker Desktop 29.7.2
  (Engine API 1.55), one stream asked for at API 1.55 and one at 1.41, while
  these ran, in order, on `nginx:1.30-alpine`, each container labelled
  `skirl.research=1`: `docker stop` (r-stop, r-stopkill: a process that
  ignores the stop signal), `docker kill` (r-kill), a process exiting 1
  (r-exit1) and 0 (r-exit0), an out-of-memory kill (r-oom, `--memory 16m`),
  a failing health check (r-unhealthy) and one that passes after 4 s
  (r-healthy), `--restart always` with a process exiting 3 (r-loop),
  `docker restart` (r-restart) and `docker rm -f`. At 1.41 the deprecated
  `status`, `id` and `from` are there too.
- `compose-api1.55.jsonl`: the same daemon, `docker compose up -d` of two
  services, `up -d` again with web's image changed (recreated: the new
  container under a temporary name, the old one stopped and removed, the new
  one renamed and started), then `docker compose down`. Compose's labels
  come as attributes; its working directory is replaced by `/srv/skirlres`.
- `daemon-restart-api1.57.jsonl`: transcribed from a run in docker:29-dind
  (Docker 29.10.1, API 1.57): dockerd stopped with SIGTERM and started
  again, with containers under `--restart always`, `--restart
  unless-stopped` (a process ignoring SIGTERM) and no restart policy. The
  IDs are stand-ins; the order, actions and attributes are as the daemon
  sent them. The events before the stop are not in a `since` query after
  it: the daemon keeps them in memory only.
- `restart-api1.55.jsonl` (docs/specs/T2.md, section 4): Docker Desktop
  29.7.2 (API 1.55) while these ran on `nginx:1.30-alpine`, labelled
  `skirl.research=1`: `docker restart` (r2-restart), `docker stop` then
  `docker start` 3 s later (r2-stopstart), a Compose project of two
  services up, `docker compose restart`, `docker compose restart web`,
  `docker compose down`, then `docker rm -f` of the two containers. A
  restart starts the container again 50 to 100 ms after its die; the
  companion's restart window (30 s) comes from these and the others here.
  Compose's working directory is replaced by `/srv/skirlres`.
