FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /agent .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates
COPY --from=build /agent /usr/local/bin/smarty-agent
EXPOSE 8099
CMD ["/usr/local/bin/smarty-agent"]
