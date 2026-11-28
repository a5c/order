package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a5c/order/internal/auth"
	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/secrets"
	"github.com/a5c/order/internal/storage"
	"github.com/a5c/order/internal/version"
)

func testServer(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	dir := t.TempDir()
	st, err := storage.Open(t.Context(), filepath.Join(dir, "order.db"), "primary")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	vault, err := secrets.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: st, Vault: vault, Version: version.Version}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return ts, &http.Client{Jar: jar, Timeout: 10 * time.Second}
}

func do(t *testing.T, c *http.Client, method, url string, body any, csrf bool) *http.Response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set(auth.CSRFHeader, auth.CSRFValue)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func decode(t *testing.T, res *http.Response, dst any) {
	t.Helper()
	defer res.Body.Close()
	if dst == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return
	}
	if err := json.NewDecoder(res.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}

func TestAPIFlow(t *testing.T) {
	ts, c := testServer(t)
	res := do(t, c, http.MethodGet, ts.URL+"/api/v1/meta", nil, false)
	var meta map[string]any
	decode(t, res, &meta)
	if meta["setup_required"] != true {
		t.Fatalf("meta %#v", meta)
	}
	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/setup", map[string]string{"username": "admin", "password": "correct horse battery"}, false)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("setup %d", res.StatusCode)
	}
	decode(t, res, nil)

	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/devices", map[string]any{
		"name": "Desk", "type": "pc", "serial_number": "SN-1",
		"warranty_end":  time.Now().AddDate(0, 0, 10).Format("2006-01-02"),
		"mac_addresses": []string{"aa-bb-cc-dd-ee-ff"},
	}, true)
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("device %d %s", res.StatusCode, b)
	}
	var dev map[string]any
	decode(t, res, &dev)
	id, _ := dev["id"].(string)
	warns, _ := dev["warnings"].([]any)
	if id == "" || len(warns) != 1 {
		t.Fatalf("device response %#v", dev)
	}

	res = do(t, c, http.MethodDelete, ts.URL+"/api/v1/devices/"+id, nil, true)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("delete %d", res.StatusCode)
	}
	decode(t, res, nil)

	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/datasets", map[string]string{
		"name": "Photos", "device_id": id, "path": "/home/photos", "importance": "high",
	}, true)
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("dataset %d %s", res.StatusCode, b)
	}
	var view map[string]any
	decode(t, res, &view)
	grade := view["grade"].(map[string]any)
	if grade["code"] != "unprotected" {
		t.Fatalf("grade %#v", grade)
	}
	ds := view["dataset"].(map[string]any)
	dsid := ds["id"].(string)
	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/datasets/"+dsid+"/copies", map[string]string{
		"kind": "backup", "location": "/mnt/backup/photos",
	}, true)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("copy %d", res.StatusCode)
	}
	decode(t, res, nil)
	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/datasets/"+dsid+"/copies", map[string]string{
		"kind": "cloud", "location": "b2://lab/photos", "last_verified": "2026-11-01",
	}, true)
	decode(t, res, nil)
	res = do(t, c, http.MethodGet, ts.URL+"/api/v1/datasets/"+dsid, nil, false)
	decode(t, res, &view)
	if view["grade"].(map[string]any)["code"] != "3-2-1" {
		t.Fatalf("grade %#v", view["grade"])
	}
	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/datasets/"+dsid+"/backup", nil, true)
	if res.StatusCode != http.StatusBadRequest {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("backup without repository %d %s", res.StatusCode, b)
	}
	decode(t, res, nil)

	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/enrollment-tokens", map[string]any{"label": "this-pc", "ttl_hours": 24}, true)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("token %d", res.StatusCode)
	}
	var issued map[string]string
	decode(t, res, &issued)
	res = do(t, c, http.MethodPost, ts.URL+"/api/v1/agent/enroll", map[string]string{"token": issued["token"], "hostname": "desk"}, false)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("enroll %d", res.StatusCode)
	}
	var enrolled map[string]string
	decode(t, res, &enrolled)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/agent/report", strings.NewReader(`{
		"hostname":"desk","os":"linux","serial_number":"SN-1","serial_available":true,
		"interfaces":[{"name":"eth0","mac":"de:ad:be:ef:00:01","mtu":1500,"up":true,"ipv4":["10.1.1.5"],"ipv6":[],"dns":["1.1.1.1"]}],
		"disks":[{"device":"/dev/sda1","mountpoint":"/","fstype":"ext4","total_bytes":100,"used_bytes":40,"free_bytes":60,"available":true}],
		"battery":{"available":false,"state":"unavailable"},
		"temperatures":[],"temperatures_available":false,"dns_servers":["1.1.1.1"]
	}`))
	req.Header.Set("Authorization", "Bearer "+enrolled["token"])
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("report %d %s", res.StatusCode, b)
	}
	res.Body.Close()
	res = do(t, c, http.MethodGet, ts.URL+"/api/v1/devices/"+id, nil, false)
	var detail map[string]any
	decode(t, res, &detail)
	if detail["telemetry"] == nil || detail["agent"] == nil {
		t.Fatalf("detail %#v", detail)
	}

	res = do(t, c, http.MethodGet, ts.URL+"/api/v1/openapi.yaml", nil, false)
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Contains(b, []byte("openapi: 3.0.3")) {
		t.Fatalf("openapi %d", res.StatusCode)
	}
	if config.DefaultListen == "" {
		t.Fatal("listen")
	}
}
