# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mediahub ./cmd/api

# ---- runtime ----
FROM debian:trixie-slim

ARG YTDLP_VERSION=2026.08.19

# ffmpeg/ffprobe for streaming (Debian's build has libx264, VAAPI, and Chromaprint for finding TV
# intros), mesa for AMD/Intel VAAPI
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg mesa-va-drivers ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL -o /usr/local/bin/yt-dlp \
      "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp_linux" \
 && chmod 0755 /usr/local/bin/yt-dlp

# yt-dlp needs a JavaScript runtime to solve YouTube's challenges; without one, signed-in
# (age-restricted) downloads fail and some formats go missing. It finds deno on the PATH
COPY --from=denoland/deno:bin-2.9.8 /deno /usr/local/bin/deno

COPY --from=build /out/mediahub /usr/local/bin/mediahub
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod 0755 /usr/local/bin/docker-entrypoint.sh

# yt-dlp unpacks itself on every run: keep that on the container's disk, not the media disk
ENV YTDLP_PATH=/usr/local/bin/yt-dlp \
    YTDLP_TMPDIR=/tmp \
    HOME=/data
WORKDIR /data

EXPOSE 9090
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
  CMD curl -fsS http://localhost:9090/health || exit 1

ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["mediahub"]
