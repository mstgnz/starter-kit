# Same Go version as the go.mod go line and CI; the three move together.
FROM golang:1.27.4-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Stamped at link time so /healthz reports the commit that serves. A plain local build
# says "dev", which is the honest answer. No tests here: -race needs cgo, so make check
# runs on a full Go image before this build.
ARG COMMIT=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X main.commit=${COMMIT}" -o /out/api ./cmd/api

# Static binary, no shell, non-root.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=builder /out/api /app/api
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/api"]
CMD ["serve"]
