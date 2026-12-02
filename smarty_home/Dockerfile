FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /agent .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates
COPY --from=build /agent /usr/local/bin/smarty-agent
COPY THIRD_PARTY_NOTICES.md /usr/share/licenses/smarty-home/THIRD_PARTY_NOTICES.md
EXPOSE 8099
CMD ["/usr/local/bin/smarty-agent"]
