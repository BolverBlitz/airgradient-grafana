package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSensorIngest(t *testing.T) {
	const measurement = `{"wifi":-43,"rco2":1347,"pm02":0,"tvoc_index":97,"nox_index":1,"atmp":21.30,"rhum":41}`
	const point = "airgradient,host=429fd wifi=-43,rco2=1347,pm02=0,tvoc_index=97,nox_index=1,atmp=21.3,rhum=41"
	const withoutPM = `{"wifi":-57,"rco2":1436,"tvoc_index":0,"nox_index":0,"atmp":17.60,"rhum":52}`
	const pointWithoutPM = "airgradient,host=429fd wifi=-57,rco2=1436,tvoc_index=0,nox_index=0,atmp=17.6,rhum=52"
	wantPoints := []string{point, pointWithoutPM, point}
	var writeCount atomic.Int32
	var influxStatus atomic.Int32
	influxStatus.Store(http.StatusNoContent)
	influx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeIndex := int(writeCount.Add(1)) - 1
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/write" {
			t.Errorf("unexpected InfluxDB request: %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("bucket") != "air quality" || query.Get("org") != "test-org" || query.Get("precision") != "s" {
			t.Errorf("unexpected query: %v", query)
		}
		if r.Header.Get("Authorization") != "Token test-token" {
			t.Error("InfluxDB token was not sent")
		}
		actual, err := io.ReadAll(r.Body)
		if err != nil || writeIndex >= len(wantPoints) || string(actual) != wantPoints[writeIndex] {
			t.Errorf("InfluxDB body = %q, err = %v", actual, err)
		}
		w.WriteHeader(int(influxStatus.Load()))
	}))
	defer influx.Close()

	host, port, err := net.SplitHostPort(influx.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("Influx_Host", host)
	t.Setenv("Influx_Port", port)
	t.Setenv("Influx_Protocol", "http")
	t.Setenv("Influx_Token", "test-token")
	t.Setenv("bucket", "air quality")
	t.Setenv("orga", "test-org")
	writer, err := influxFromEnv()
	if err != nil {
		t.Fatal(err)
	}

	store := &deviceStore{path: filepath.Join(t.TempDir(), "data", "store.json")}
	handler := sensorHandler(store, writer)
	post := func(body string, wantStatus int) string {
		t.Helper()
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/sensors/airgradient/429fd", strings.NewReader(body)))
		if resp.Code != wantStatus {
			t.Fatalf("status = %d, want %d, body = %s", resp.Code, wantStatus, resp.Body.String())
		}
		return resp.Body.String()
	}

	post(measurement, http.StatusForbidden)
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	var devices map[string]bool
	if err := json.Unmarshal(data, &devices); err != nil {
		t.Fatal(err)
	}
	if allowed, exists := devices["429fd"]; !exists || allowed {
		t.Fatalf("expected a pending device, got %s", data)
	}
	if err := os.WriteFile(store.path, []byte(`{"429fd":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	post(`{"rco2":1347}`, http.StatusBadRequest)
	post(`{"wifi":-57,"atmp":17.6,"pm02":null}`, http.StatusBadRequest)
	post(`{"wifi":-57,"atmp":17.6,"unexpected":0}`, http.StatusBadRequest)
	post(measurement+strings.Repeat(" ", 4096), http.StatusRequestEntityTooLarge)
	if writeCount.Load() != 0 {
		t.Fatal("a rejected request reached InfluxDB")
	}
	if body := post(measurement, http.StatusOK); body != "ok" {
		t.Fatalf("successful request returned %q", body)
	}
	post(withoutPM, http.StatusOK)
	influxStatus.Store(http.StatusUnauthorized)
	post(measurement, http.StatusBadGateway)
	if count := writeCount.Load(); count != int32(len(wantPoints)) {
		t.Errorf("InfluxDB write count = %d, want %d", count, len(wantPoints))
	}
}
