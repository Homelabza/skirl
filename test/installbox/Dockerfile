# A disposable machine for following docs/install.md (docs/specs/T1a.md,
# section 8): Ubuntu with systemd as its init, its own Docker, and a
# reader with passwordless sudo, as the guide expects. CI's runners are
# permanent VMs, so the guide's apt installs, /etc/hosts lines, test CA,
# systemd units and ports happen in here, and the box is deleted after.
# test/installbox/run.sh starts it (privileged: systemd and Docker need it).
FROM ubuntu:26.04@sha256:d66b366dac61b575bee2aef07e9c26e8070096fbe84a3d4d3eb0da069b5d76db
ENV DEBIAN_FRONTEND=noninteractive
# Mirrors that do not answer fail the build in under three minutes, with
# apt's own lines in the log (run.sh builds with --progress=plain), not
# after ten with none. apt gives up on a request that gets no answer for
# 15 s and tries it 3 more times, and an update that cannot fetch an index
# fails: an address that never answers fails in 25 s. A mirror that takes
# the connection and then says nothing costs 30 s a request, request after
# request, so the update and the install have APT_SECONDS in all. On CI's
# runners the whole box starts in 40 s, so a good build uses a fraction of
# it; on a slower link, raise it (run.sh: SKIRL_INSTALLBOX_APT_SECONDS).
# The file stays in the box, so CI's apt runs in it (Caddy, nginx) get the
# same.
RUN printf '%s\n' 'Acquire::Retries "3";' 'Acquire::http::Timeout "15";' 'Acquire::https::Timeout "15";' \
      'APT::Update::Error-Mode "any";' > /etc/apt/apt.conf.d/80-skirl-ci
ARG APT_SECONDS=120
RUN timeout "$APT_SECONDS" sh -c 'apt-get update -q && apt-get install -y -q --no-install-recommends \
      systemd systemd-sysv dbus sudo ca-certificates curl openssl python3 iproute2 dnsutils docker.io docker-compose-v2' \
 || { e=$?; [ "$e" -ne 124 ] || echo "apt-get was not done within $APT_SECONDS s: the mirrors are not answering, or too slowly" >&2; exit "$e"; }; \
    apt-get clean && rm -rf /var/lib/apt/lists/* \
 && useradd -m -s /bin/bash -G sudo,docker reader \
 && echo 'reader ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/reader && chmod 0440 /etc/sudoers.d/reader \
 && systemctl enable docker
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
