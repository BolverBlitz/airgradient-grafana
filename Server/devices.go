package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

type deviceStore struct {
	path string
	mu   sync.Mutex
}

func (store *deviceStore) allowed(chipID string) (bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()

	devices := make(map[string]bool)
	data, err := os.ReadFile(store.path)
	if err == nil {
		if err := json.Unmarshal(data, &devices); err != nil {
			return false, err
		}
		if devices == nil {
			return false, errors.New("device store must contain a JSON object")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if allowed, exists := devices[chipID]; exists {
		return allowed, nil
	}

	devices[chipID] = false
	data, err = json.MarshalIndent(devices, "", "    ")
	if err != nil {
		return false, err
	}
	dir := filepath.Dir(store.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	file, err := os.CreateTemp(dir, ".store-*.json")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(data, '\n'))
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return false, err
	}
	return false, os.Rename(file.Name(), store.path)
}
