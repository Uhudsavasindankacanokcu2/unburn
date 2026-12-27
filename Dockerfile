FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/unburn ./cmd/unburn

FROM scratch
COPY --from=builder /out/unburn /unburn
ENTRYPOINT ["/unburn"]
