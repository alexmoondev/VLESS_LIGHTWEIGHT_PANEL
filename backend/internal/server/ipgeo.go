package server

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
	"vlesspanel/backend/internal/standalone"
)

type geoResolver struct {
	mu      sync.Mutex
	db      *maxminddb.Reader
	retryAt time.Time
}

func (r *geoResolver) lookup(ctx context.Context, rows []standalone.IPRow) (map[string]string, error) {
	countries := make(map[string]string)
	if len(rows) == 0 {
		return countries, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	if !now.Before(r.retryAt) {
		db, err := loadCountryDB(ctx, now)
		switch {
		case err == nil:
			if r.db != nil {
				_ = r.db.Close()
			}
			r.db = db
			r.retryAt = now.Add(24 * time.Hour)
		case ctx.Err() != nil:
			return nil, ctx.Err()
		default:
			r.retryAt = now.Add(5 * time.Minute)
		}
	}
	if r.db == nil {
		return nil, errors.New("country database is unavailable")
	}
	for _, row := range rows {
		ip, err := netip.ParseAddr(row.Address)
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			continue
		}
		var code string
		if err := r.db.Lookup(ip).DecodePath(&code, "country", "iso_code"); err == nil && len(code) == 2 {
			countries[row.Address] = code
		}
	}
	return countries, nil
}

func loadCountryDB(ctx context.Context, now time.Time) (*maxminddb.Reader, error) {
	client := http.Client{Timeout: 15 * time.Second}
	for _, month := range []time.Time{now, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)} {
		url := fmt.Sprintf("https://download.db-ip.com/free/dbip-country-lite-%s.mmdb.gz", month.Format("2006-01"))
		db, err := downloadCountryDB(ctx, &client, url)
		if err == nil {
			return db, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("could not download DB-IP Country Lite")
}

func downloadCountryDB(ctx context.Context, client *http.Client, url string) (*maxminddb.Reader, error) {
	const limit = 20 << 20
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("country database returned HTTP %d", res.StatusCode)
	}
	gz, err := gzip.NewReader(io.LimitReader(res.Body, limit))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	data, err := io.ReadAll(io.LimitReader(gz, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("country database exceeds size limit")
	}
	db, err := maxminddb.OpenBytes(data)
	if err != nil {
		return nil, err
	}
	if err := db.Verify(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (s *Server) handleDashboardIPs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.xray.IPDashboard(r.URL.Query().Get("client")))
}

func (s *Server) handleCountryBlocks(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Countries []string `json:"countries"`
		Blocked   *bool    `json:"blocked"`
	}
	if err := readJSON(w, r, &input, 4<<10); err != nil || input.Blocked == nil {
		httpError(w, http.StatusBadRequest, "invalid country block settings")
		return
	}
	if err := s.xray.SetCountriesBlocked(input.Countries, *input.Blocked); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleDashboardIPs(w, r)
}

func (s *Server) handleBlockIPGroup(w http.ResponseWriter, r *http.Request) {
	var input standalone.IPGroup
	if err := readJSON(w, r, &input, 32<<10); err != nil {
		httpError(w, http.StatusBadRequest, "invalid IP group")
		return
	}
	id := r.PathValue("id")
	if err := s.xray.BlockClientIPs(id, input.Prefix, input.Addresses); err != nil {
		if errors.Is(err, standalone.ErrNotFound) {
			httpError(w, http.StatusNotFound, err.Error())
		} else {
			httpError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.xray.IPDashboard(id))
}

func (s *Server) handleScanIPGeo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	result := s.xray.IPDashboard(id)
	if result.ClientID != id {
		httpError(w, http.StatusNotFound, "client not found")
		return
	}
	countries, err := s.ipGeo.lookup(r.Context(), result.Rows)
	if err != nil {
		httpError(w, http.StatusServiceUnavailable, "GEO database unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"countries": countries})
}
