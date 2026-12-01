FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /sherpa ./cmd/sherpa

FROM alpine:3.22

RUN apk add --no-cache ca-certificates

WORKDIR /app

COPY --from=builder /sherpa /sherpa
COPY docker-entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /docker-entrypoint.sh

ENV DB_PATH=/data/sherpa.db
ENV GAME_PROFILE=/app/config/warframe.yaml
ENV HEALTH_ADDR=:8080

# The repo is copied only for the game profile and curated guidance.
COPY --from=builder /app/config /app/config
COPY --from=builder /app/curated /app/curated
COPY --from=builder /app/eval /app/eval

EXPOSE 8080

ENTRYPOINT ["/docker-entrypoint.sh"]
CMD ["/sherpa"]
