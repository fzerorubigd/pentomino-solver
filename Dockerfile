# The chat bot. The token comes from TELEGRAM_BOT_TOKEN at run time; solutions
# and the index are kept in /data, which should be a volume.
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pentomino-bot ./cmd/pentomino-bot \
	&& mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/pentomino-bot /pentomino-bot
COPY --from=build --chown=nonroot:nonroot /out/data /data
VOLUME /data
ENTRYPOINT ["/pentomino-bot", "-data", "/data"]
