# ---- Build Stage ----
FROM golang:1.25-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/minicrawl .

# ---- Runtime Stage ----
FROM alpine:3.20

RUN apk add --no-cache ca-certificates

WORKDIR /app
COPY --from=builder /app/minicrawl .

EXPOSE 3000

ENV PORT=3000

CMD ["/app/minicrawl"]
