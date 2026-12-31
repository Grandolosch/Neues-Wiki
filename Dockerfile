FROM node:22-alpine AS oberflaeche
WORKDIR /bau/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.27-alpine AS programm
WORKDIR /bau
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY beispiele/ beispiele/
COPY --from=oberflaeche /bau/internal/web/dist internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /wiki ./cmd/wiki

# Im fertigen Abbild liegt nur das Programm, keine Shell und keine Werkzeuge.
FROM scratch
COPY --from=programm /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=programm /wiki /wiki
USER 1000:1000
ENV WIKI_DATEN=/daten WIKI_SICHERUNGEN=/sicherungen WIKI_LAUSCHT=:8000
ENTRYPOINT ["/wiki"]
