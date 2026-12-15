# MPT-API: statisches Go-Binary in einem minimalen Image (Render, Coolify, lokal).
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# distroless/static enthält CA-Zertifikate und Zeitzonendaten (TZ_STUDIO).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
ENV ADDR=:8080 \
    UPLOAD_DIR=/tmp/uploads
EXPOSE 8080
ENTRYPOINT ["/api"]
