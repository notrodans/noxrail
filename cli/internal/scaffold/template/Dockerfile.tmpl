FROM golang:1.26.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY bot ./bot
COPY main.go ./
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/bot .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/bot /bot
ENTRYPOINT ["/bot"]
