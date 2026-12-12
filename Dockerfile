# Build image
FROM golang:1.26-bookworm AS build-stage

ENV SND_TAGS=LIBUSB
ENV SND_RELEASE_DIR=/app
ENV SND_APP_NAME=snd

WORKDIR /build
RUN mkdir /app

COPY --from=oven/bun:1.4.3 /usr/local/bin/bun /usr/local/bin/bun
RUN apt-get update -y &&\
    apt-get -y install libusb-1.0-0-dev pkg-config bzip2 &&\
    apt-get -y clean &&\
    apt-get autoremove &&\
    rm -rf /var/lib/apt/lists/*
COPY . .
RUN cd /build/frontend && bun install --frozen-lockfile && bun run build

RUN ./build.sh

# Release image
FROM ubuntu:latest
WORKDIR /app

RUN apt-get -y update &&\
    apt-get -y install \
      adduser \
      libusb-1.0.0-dev \
      pkg-config \
      curl &&\
    curl -LO https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb &&\
    apt-get install -y ./google-chrome-stable_current_amd64.deb &&\
    apt-get -y clean &&\
    apt-get autoremove &&\
    rm -rf /var/lib/apt/lists/* &&\
    rm google-chrome-stable_current_amd64.deb

COPY --from=build-stage /app /app
RUN adduser --system --group --home /home/app app && chown app:app /app
USER app
# Listen on all interfaces so the published port is reachable from outside the container.
ENV SND_BIND=:7123
EXPOSE 7123
CMD ["/app/snd"]
