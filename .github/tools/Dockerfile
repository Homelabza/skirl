# The images the workflows run that are not built from this repository,
# pinned by tag and digest (SEC1 CI4). Nothing builds this file: each
# workflow reads the FROM line of the stage it needs
# (scripts/ci/pinned-images.sh), and Dependabot's docker ecosystem
# (.github/dependabot.yml) proposes new tags and digests here, as it does
# for the Dockerfiles.
#
# buildkit: the BuildKit daemon docker/setup-buildx-action starts
#   (driver-opts image=), with the Dockerfile frontend built in. Without it
#   buildx runs moby/buildkit:buildx-stable-1, a tag that moves.
# syft: makes the release's SBOM (release.yml). anchore/sbom-action fetches
#   syft's installer by tag and checks it only against that release's own
#   checksums file.
FROM moby/buildkit:v0.35.1@sha256:baf6138eb8c37644800c7c913fba051e840ebb9ba13eaf92d92ef9a1712d0b4c AS buildkit
FROM anchore/syft:v1.57.2@sha256:e97e20b6e6d1699c60296b66ab337941724f9bd06ac279d893eda89601fc4b2a AS syft
