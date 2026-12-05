// Package spoolman is a small client for the parts of the Spoolman REST API
// (/api/v1) that spoolctl uses.
package spoolman

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to one Spoolman server.
type Client struct {
	base    string // .../api/v1
	http    *http.Client
	Verbose io.Writer // when set, requests are logged here
}

// New returns a client for baseURL (e.g. http://host:7912). A trailing
// /api/v1 is accepted.
func New(baseURL string, timeout time.Duration) (*Client, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("Spoolman URL not set: use --spoolman-url or SPOOLMAN_URL")
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Spoolman URL %q", baseURL)
	}
	b := strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(b, "/api/v1") {
		b += "/api/v1"
	}
	return &Client{base: b, http: &http.Client{Timeout: timeout}}, nil
}

// Vendor is a Spoolman vendor.
type Vendor struct {
	ID               int               `json:"id"`
	Name             string            `json:"name"`
	EmptySpoolWeight *float64          `json:"empty_spool_weight"`
	ExternalID       *string           `json:"external_id"`
	Extra            map[string]string `json:"extra"`
}

// Filament is a Spoolman filament.
type Filament struct {
	ID              int               `json:"id"`
	Name            *string           `json:"name"`
	Vendor          *Vendor           `json:"vendor"`
	Material        *string           `json:"material"`
	Density         float64           `json:"density"`
	Diameter        float64           `json:"diameter"`
	Weight          *float64          `json:"weight"`
	SpoolWeight     *float64          `json:"spool_weight"`
	ColorHex        *string           `json:"color_hex"`
	MultiColorHexes *string           `json:"multi_color_hexes"`
	ExternalID      *string           `json:"external_id"`
	Extra           map[string]string `json:"extra"`
}

// Spool is a Spoolman spool (only the fields spoolctl reads).
type Spool struct {
	ID       int               `json:"id"`
	Filament Filament          `json:"filament"`
	Archived bool              `json:"archived"`
	Extra    map[string]string `json:"extra"`
}

// ExternalFilament is an entry in Spoolman's external catalogue (SpoolmanDB).
type ExternalFilament struct {
	ID           string   `json:"id"`
	Manufacturer string   `json:"manufacturer"`
	Name         string   `json:"name"`
	Material     string   `json:"material"`
	Density      float64  `json:"density"`
	Weight       float64  `json:"weight"`
	SpoolWeight  *float64 `json:"spool_weight"`
	Diameter     float64  `json:"diameter"`
	ColorHex     *string  `json:"color_hex"`
	ColorHexes   []string `json:"color_hexes"`
	ExtruderTemp *int     `json:"extruder_temp"`
	BedTemp      *int     `json:"bed_temp"`
	Finish       *string  `json:"finish"`
}

// Field is a configured extra field.
type Field struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	FieldType string `json:"field_type"`
}

// Info is /info.
type Info struct {
	Version        string `json:"version"`
	ExternalDBName string `json:"external_db_name"`
}

// NewVendor is the body for POST /vendor.
type NewVendor struct {
	Name             string   `json:"name"`
	EmptySpoolWeight *float64 `json:"empty_spool_weight,omitempty"`
	ExternalID       *string  `json:"external_id,omitempty"`
}

// NewFilament is the body for POST /filament.
type NewFilament struct {
	Name                 string   `json:"name"`
	VendorID             int      `json:"vendor_id"`
	Material             string   `json:"material"`
	Density              float64  `json:"density"`
	Diameter             float64  `json:"diameter"`
	Weight               *float64 `json:"weight,omitempty"`
	SpoolWeight          *float64 `json:"spool_weight,omitempty"`
	ColorHex             *string  `json:"color_hex,omitempty"`
	MultiColorHexes      *string  `json:"multi_color_hexes,omitempty"`
	MultiColorDirection  *string  `json:"multi_color_direction,omitempty"`
	SettingsExtruderTemp *int     `json:"settings_extruder_temp,omitempty"`
	SettingsBedTemp      *int     `json:"settings_bed_temp,omitempty"`
	ExternalID           *string  `json:"external_id,omitempty"`
}

// NewSpool is the body for POST /spool.
type NewSpool struct {
	FilamentID    int               `json:"filament_id"`
	Price         *float64          `json:"price,omitempty"`
	InitialWeight *float64          `json:"initial_weight,omitempty"`
	SpoolWeight   *float64          `json:"spool_weight,omitempty"`
	Location      *string           `json:"location,omitempty"`
	Comment       *string           `json:"comment,omitempty"`
	Extra         map[string]string `json:"extra,omitempty"`
}

// Info returns the server version.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var v Info
	return v, c.do(ctx, http.MethodGet, "/info", nil, &v)
}

// Vendors lists all vendors.
func (c *Client) Vendors(ctx context.Context) ([]Vendor, error) {
	var v []Vendor
	return v, c.do(ctx, http.MethodGet, "/vendor", nil, &v)
}

// Filaments lists all filaments.
func (c *Client) Filaments(ctx context.Context) ([]Filament, error) {
	var v []Filament
	return v, c.do(ctx, http.MethodGet, "/filament", nil, &v)
}

// Spools lists all spools, archived ones included.
func (c *Client) Spools(ctx context.Context) ([]Spool, error) {
	var v []Spool
	return v, c.do(ctx, http.MethodGet, "/spool?allow_archived=true", nil, &v)
}

// ExternalFilaments lists the whole external catalogue.
func (c *Client) ExternalFilaments(ctx context.Context) ([]ExternalFilament, error) {
	var v []ExternalFilament
	return v, c.do(ctx, http.MethodGet, "/external/filament", nil, &v)
}

// SpoolFields lists the spool extra fields.
func (c *Client) SpoolFields(ctx context.Context) ([]Field, error) {
	var v []Field
	return v, c.do(ctx, http.MethodGet, "/field/spool", nil, &v)
}

// AddSpoolField creates a text extra field on spools.
func (c *Client) AddSpoolField(ctx context.Context, key, name string) error {
	body := map[string]any{"name": name, "field_type": "text"}
	return c.do(ctx, http.MethodPost, "/field/spool/"+url.PathEscape(key), body, nil)
}

// CreateVendor creates a vendor.
func (c *Client) CreateVendor(ctx context.Context, v NewVendor) (Vendor, error) {
	var out Vendor
	return out, c.do(ctx, http.MethodPost, "/vendor", v, &out)
}

// CreateFilament creates a filament.
func (c *Client) CreateFilament(ctx context.Context, f NewFilament) (Filament, error) {
	var out Filament
	return out, c.do(ctx, http.MethodPost, "/filament", f, &out)
}

// CreateSpool creates a spool.
func (c *Client) CreateSpool(ctx context.Context, s NewSpool) (Spool, error) {
	var out Spool
	return out, c.do(ctx, http.MethodPost, "/spool", s, &out)
}

// ExtraString encodes a value for an extra field: Spoolman stores every
// extra value as a JSON-encoded string.
func ExtraString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ExtraValue decodes an extra field value written by ExtraString. Values that
// are not JSON strings are returned as they are.
func ExtraValue(raw string) string {
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		return s
	}
	return raw
}

// APIError is a non-2xx response.
type APIError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Spoolman %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Spoolman %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if c.Verbose != nil {
		fmt.Fprintf(c.Verbose, "%s %s -> %d (%s)\n", method, c.base+path, resp.StatusCode, time.Since(start).Round(time.Millisecond))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return &APIError{Method: method, Path: path, Status: resp.StatusCode, Body: string(data)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("Spoolman %s %s: decoding response: %w", method, path, err)
	}
	return nil
}
