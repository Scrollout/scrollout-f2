FROM docker:29-cli@sha256:cc8dfc3346c62e18fef4a763004e6a4a09edbe23c2796b5a531bc416fea27439 AS docker
FROM alpine/k8s:1.37.4@sha256:cab28545efcaa712d0493994d01040683f625ee4db65aa43c37d8e666a65a887 AS kubernetes
FROM busybox:1.37-musl@sha256:ab3c17bffe320906cb217e1ef8d840a2c188a4a133b53216f6f10acb6360981d AS busybox

FROM mcr.microsoft.com/playwright:v1.66.1-noble@sha256:6e51ecafc37cbc4a35e851b5610767561f89e7f0de7d2e91032b74a24f854199
COPY --from=docker /usr/local/bin/docker /usr/local/bin/docker
COPY --from=kubernetes /usr/bin/kubectl /usr/local/bin/kubectl
# The image has no program that adds a route.
COPY --from=busybox /bin/busybox /usr/local/bin/busybox
# certutil gives the test CA to the browser. Ubuntu keeps only the newest version, so a fixed one stops the build later.
# Without the option, apt repeats a failed download three times, after fixed waits.
# hadolint ignore=DL3008
RUN apt-get -o Acquire::Retries=0 update && apt-get -o Acquire::Retries=0 install --yes --no-install-recommends libnss3-tools && rm -rf /var/lib/apt/lists/*
WORKDIR /tests
