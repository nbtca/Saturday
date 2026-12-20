FROM golang AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -v -o saturday .

FROM alpine:latest AS deploy
ENV TZ=Asia/Shanghai
RUN apk add --no-cache tzdata  &&\
  mkdir /app

WORKDIR /app
COPY --from=builder /app/saturday /app
COPY --from=builder /app/migrations /app/migrations

ENV Port=80

EXPOSE 80
ENTRYPOINT [ "./saturday" ]