FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./

COPY internal ./internal

ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.Version=${VERSION}" -o /out/w7-agent .

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/w7-agent /usr/local/bin/w7-agent

VOLUME ["/data"]
USER nonroot:nonroot

ENTRYPOINT ["/usr/local/bin/w7-agent", "run"]
