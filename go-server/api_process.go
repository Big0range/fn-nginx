package main

import (
	"net/http"
)

func handleStatus(w http.ResponseWriter, r *http.Request, token string) error {
	writeJSON(w, http.StatusOK, nginxStatus())
	return nil
}

func handleLoad(w http.ResponseWriter, r *http.Request, token string) error {
	writeJSON(w, http.StatusOK, nginxLoad())
	return nil
}

func handlePerfGet(w http.ResponseWriter, r *http.Request, token string) error {
	writeJSON(w, http.StatusOK, performance())
	return nil
}

func handlePerfPut(w http.ResponseWriter, r *http.Request, token string) error {
	body := readJSONMap(r.Body, maxJSONBody)
	valuesRaw, ok := body["values"]
	if !ok {
		valuesRaw = nil
	}
	var result PerfResponse
	err := serialized(func() error {
		res, err := updatePerformance(valuesRaw)
		if err != nil {
			return err
		}
		result = res
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func handleStart(w http.ResponseWriter, r *http.Request, token string) error {
	res, err := nginxStart()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func handleStop(w http.ResponseWriter, r *http.Request, token string) error {
	res, err := nginxStop()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func handleReload(w http.ResponseWriter, r *http.Request, token string) error {
	res, err := nginxReload()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}
