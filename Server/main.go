package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}
	port := envDefault("PORT", "4000")
	if err := validatePort("PORT", port); err != nil {
		return err
	}
	writer, err := influxFromEnv()
	if err != nil {
		return err
	}

	server := http.Server{
		Addr:              ":" + port,
		Handler:           sensorHandler(&deviceStore{path: "data/store.json"}, writer),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	log.Printf("Listening on %s", listener.Addr())
	return server.Serve(listener)
}

func influxFromEnv() (influxWriter, error) {
	host := os.Getenv("Influx_Host")
	token := os.Getenv("Influx_Token")
	bucket := os.Getenv("bucket")
	org := os.Getenv("orga")
	if host == "" || token == "" || bucket == "" || org == "" {
		return influxWriter{}, errors.New("set Influx_Host, Influx_Token, bucket and orga")
	}
	if strings.ContainsAny(host, "/?#@") {
		return influxWriter{}, errors.New("Influx_Host must contain only the hostname or IP address")
	}
	scheme := envDefault("Influx_Protocol", "https")
	if scheme != "http" && scheme != "https" {
		return influxWriter{}, errors.New("Influx_Protocol must be http or https")
	}
	port := os.Getenv("Influx_Port")
	if port != "" {
		if err := validatePort("Influx_Port", port); err != nil {
			return influxWriter{}, err
		}
		host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	} else if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	query := url.Values{"bucket": {bucket}, "org": {org}, "precision": {"s"}}
	endpoint := url.URL{Scheme: scheme, Host: host, Path: "/api/v2/write", RawQuery: query.Encode()}
	return influxWriter{
		endpoint: endpoint.String(),
		token:    token,
		client:   &http.Client{Timeout: 8 * time.Second},
	}, nil
}

func envDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func validatePort(name, value string) error {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("%s must be a port number between 1 and 65535", name)
	}
	return nil
}
