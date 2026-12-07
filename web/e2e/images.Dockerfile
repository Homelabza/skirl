# The container images the end-to-end tests run, each by tag and digest, so
# a new release or a moved tag cannot change what the tests prove (SEC1 CI4).
# Nothing builds this file: the tests read it (images.ts), and Dependabot's
# docker ecosystem proposes new tags and digests here (.github/dependabot.yml).
#
# The proxies behind which proxies.spec.ts runs every fix of the wizard.
FROM nginx:1.31.10-alpine@sha256:7fc0fb4af7bf006aeb31aea88069976060f8f0a0a86b667126742cc17f4e31ae AS nginx
FROM caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0 AS caddy
FROM traefik:v3.8.0@sha256:00c9734983e74ae35a1fc18eaee9e9da13f3dde95c4e45b3b8c3b60e0dbd2d17 AS traefik
# The tools webhooks.spec.ts runs for real.
FROM prom/alertmanager:v0.35.1@sha256:4e3d029e69c7f61dd53a2b31a3dc427a2b81736cffca185c0854075e07969e36 AS alertmanager
FROM gitea/gitea:28.4.0@sha256:aa90e8f00b755b0d665214ab9c14447ea44d3190dbe6b6d0cb46cd9c4f55d309 AS gitea
FROM grafana/grafana:13.3.2@sha256:81556409ba48b2b922e0adb69a2511337d8ba7578f11962eefa6149a2d815101 AS grafana
# Docker 29.10.1 (API 1.57), the daemon docker.spec.ts runs the companion
# against, and the containers it starts there: busybox-before is the image a
# watched stack is updated from. It is another build of busybox (musl), not
# an older version: Dependabot moves every tag to the newest of its own kind,
# so two versions of one build become the same image and the update changes
# nothing (#25); two builds stay two images (web/tools/e2eImages.test.ts).
FROM docker:29.10.1-dind@sha256:788c403e819858c41171119a6fa32ac79431d3ea5b50596a9712a5a7db5a1679 AS dind
FROM busybox:1.38@sha256:a46257e06c82ad85242d0d38077d0a52d9896389ca60a1a59d3463db586e5fa4 AS busybox
FROM busybox:1.38-musl@sha256:80e38f9a1b39188b8bdb28879178edb322a4402b081a9aedda1924609decd6f6 AS busybox-before
# The Wazuh manager wazuh.spec.ts installs Skirl's integration in.
FROM wazuh/wazuh-manager:4.14.11@sha256:3d0e5752ea98cb3b036530074cd9851dce6ab1fa01122e0d939226b766389a6d AS wazuh
