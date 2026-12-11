FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY dashboard/ ./dashboard/
RUN CGO_ENABLED=0 go build -trimpath -o /out/cloud-notes-api .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates
COPY --from=build /out/cloud-notes-api /usr/local/bin/cloud-notes-api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/cloud-notes-api"]
