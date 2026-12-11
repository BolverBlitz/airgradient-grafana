package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
)

var sensorFields = []struct {
	name     string
	min, max float64
	required bool
}{
	{"wifi", -1024, 0, true},
	{"rco2", 0, 100000, false},
	{"pm02", 0, 100000, false},
	{"tvoc_index", 0, 100000, false},
	{"nox_index", 0, 100000, false},
	{"atmp", -60, 100000, true},
	{"rhum", 0, 200, false},
}

var tagEscaper = strings.NewReplacer("\\", "\\\\", ",", "\\,", "=", "\\=", " ", "\\ ")

func sensorHandler(devices *deviceStore, influx influxWriter) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /sensors/airgradient/{chipID}", func(w http.ResponseWriter, r *http.Request) {
		chipID := r.PathValue("chipID")
		if strings.ContainsAny(chipID, "\r\n\x00") {
			writeError(w, http.StatusBadRequest, "Invalid device ID")
			return
		}
		allowed, err := devices.allowed(chipID)
		if err != nil {
			log.Printf("Read or update device store: %v", err)
			writeError(w, http.StatusInternalServerError, "Device store unavailable")
			return
		}
		if !allowed {
			log.Printf("Device %q rejected: not approved in %s", chipID, devices.path)
			writeError(w, http.StatusForbidden, "Device not allowed")
			return
		}

		body := http.MaxBytesReader(w, r.Body, 4096)
		fields, err := readFields(body)
		var sizeError *http.MaxBytesError
		switch {
		case errors.As(err, &sizeError):
			log.Printf("Measurement from %q rejected: body too large", chipID)
			writeError(w, http.StatusRequestEntityTooLarge, "Measurement is too large")
			return
		case err != nil:
			log.Printf("Measurement from %q rejected: %v", chipID, err)
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		point := "airgradient,host=" + tagEscaper.Replace(chipID) + " " + fields
		if err := influx.write(r.Context(), point); err != nil {
			log.Printf("Write measurement for %q: %v", chipID, err)
			writeError(w, http.StatusBadGateway, "InfluxDB write failed")
			return
		}
		log.Printf("Measurement from %q stored in InfluxDB", chipID)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "ok")
	})
	return mux
}

func readFields(body io.Reader) (string, error) {
	decoder := json.NewDecoder(body)
	var values map[string]*json.Number
	if err := decoder.Decode(&values); err != nil {
		return "", fmt.Errorf("invalid measurement JSON: %w", err)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			return "", err
		}
		return "", errors.New("expected a single measurement object")
	}
	fields := make([]string, 0, len(sensorFields))
	for _, field := range sensorFields {
		number, present := values[field.name]
		if !present && !field.required {
			continue
		}
		if number == nil {
			return "", fmt.Errorf("missing numeric field %q", field.name)
		}
		value, err := number.Float64()
		if err != nil || math.IsNaN(value) || value < field.min || value > field.max {
			return "", fmt.Errorf("field %q must be between %g and %g", field.name, field.min, field.max)
		}
		fields = append(fields, field.name+"="+strconv.FormatFloat(value, 'g', -1, 64))
	}
	if len(values) != len(fields) {
		return "", errors.New("measurement contains unknown fields")
	}
	return strings.Join(fields, ","), nil
}

type influxWriter struct {
	endpoint string
	token    string
	client   *http.Client
}

func (influx influxWriter) write(ctx context.Context, point string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, influx.endpoint, strings.NewReader(point))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+influx.token)
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp, err := influx.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("InfluxDB returned %s", resp.Status)
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"message": message})
}
