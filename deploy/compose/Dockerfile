# syntax=docker/dockerfile:1

FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# As in a release: no debug data (-s -w). Error traces keep function, file, and line.
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/inbaid ./cmd/inbaid

FROM debian:bookworm-slim
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --system --uid 10001 --user-group --no-create-home --shell /usr/sbin/nologin inbaid
COPY --from=build /out/inbaid /usr/local/bin/inbaid
COPY deploy/compose/inbaid-entrypoint.sh /entrypoint.sh
RUN chmod 755 /entrypoint.sh
EXPOSE 8787
# No USER line on purpose. config.json comes from the host and only its owner,
# whose uid the image cannot know, or root may read it. The entrypoint starts as
# root, copies that file for the inbaid user, and runs inbaid as that user.
ENTRYPOINT ["/entrypoint.sh"]
# The commit inbaid is built from, as the person who builds gives it: .git is not
# in the build context, so Go cannot record it. Last, so that a new value keeps
# the cached layers above.
ARG INBAI_COMMIT=""
LABEL org.opencontainers.image.revision="$INBAI_COMMIT"
