# Build stage: compile a fully static binary (the SQLite driver is pure Go,
# so CGO can stay off and the result runs on any Linux).
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/finmail ./cmd/finmail

# Runtime stage: minimal image with CA certs (TLS to Gmail/Telegram) and
# timezone data (local timestamps in notifications).
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /data
COPY --from=build /bin/finmail /usr/local/bin/finmail
ENTRYPOINT ["finmail"]
