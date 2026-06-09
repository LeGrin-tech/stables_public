FROM node:20-alpine AS dashboard
WORKDIR /dashboard
COPY dashboard/package*.json ./
RUN npm ci
COPY dashboard/ ./
RUN npm run build

FROM golang:1.26-alpine AS gateway
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY gateway ./gateway
COPY migrations ./migrations
COPY --from=dashboard /dashboard/dist ./dashboard/dist
RUN CGO_ENABLED=0 go build -o /usr/local/bin/stables ./gateway/cmd/gateway

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=gateway /usr/local/bin/stables /usr/local/bin/stables
COPY --from=gateway /app/migrations ./migrations
COPY --from=gateway /app/dashboard/dist ./dashboard/dist
ENV PORT=8080
ENV MIGRATIONS_PATH=/app/migrations
ENV DASHBOARD_DIR=/app/dashboard/dist
EXPOSE 8080
ENTRYPOINT ["stables"]
