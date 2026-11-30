# A disposable machine for following docs/install.md (docs/specs/T1a.md,
# section 8): Ubuntu with systemd as its init, its own Docker, and a
# reader with passwordless sudo, as the guide expects. CI's runners are
# permanent VMs, so the guide's apt installs, /etc/hosts lines, test CA,
# systemd units and ports happen in here, and the box is deleted after.
# test/installbox/run.sh starts it (privileged: systemd and Docker need it).
FROM ubuntu:26.04@sha256:d66b366dac61b575bee2aef07e9c26e8070096fbe84a3d4d3eb0da069b5d76db
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update -q \
 && apt-get install -y -q --no-install-recommends systemd systemd-sysv dbus sudo ca-certificates curl openssl \
      python3 iproute2 dnsutils docker.io docker-compose-v2 \
 && apt-get clean && rm -rf /var/lib/apt/lists/* \
 && useradd -m -s /bin/bash -G sudo,docker reader \
 && echo 'reader ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/reader && chmod 0440 /etc/sudoers.d/reader \
 && systemctl enable docker
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
