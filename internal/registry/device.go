package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrInvalid marks a caller-facing validation error.
var ErrInvalid = errors.New("invalid")

func invalid(msg string) error {
	return fmt.Errorf("%w: %s", ErrInvalid, msg)
}

// Identifier is a named extra id such as an asset tag.
type Identifier struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Warning is a warranty or insurance date approaching or past.
type Warning struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Days   int    `json:"days"`
	Date   string `json:"date"`
}

// Device is one physical or virtual thing the admin owns.
type Device struct {
	ID                 string       `json:"id"`
	OriginControllerID string       `json:"origin_controller_id,omitempty"`
	Name               string       `json:"name"`
	Type               string       `json:"type"`
	Manufacturer       string       `json:"manufacturer"`
	Model              string       `json:"model"`
	SerialNumber       string       `json:"serial_number"`
	IMEI               string       `json:"imei"`
	MACAddresses       []string     `json:"mac_addresses"`
	OtherIdentifiers   []Identifier `json:"other_identifiers"`
	PurchaseDate       string       `json:"purchase_date"`
	Price              string       `json:"price"`
	Currency           string       `json:"currency"`
	Vendor             string       `json:"vendor"`
	WarrantyEnd        string       `json:"warranty_end"`
	InsuranceProvider  string       `json:"insurance_provider"`
	PolicyNumber       string       `json:"policy_number"`
	InsuranceEnd       string       `json:"insurance_end"`
	Notes              string       `json:"notes"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
	AgentID            string       `json:"agent_id,omitempty"`
	LastSeenAt         *time.Time   `json:"last_seen_at,omitempty"`
	Warnings           []Warning    `json:"warnings,omitempty"`
}

// Dataset is a path whose copies we track. RepositoryID selects the Kopia
// filesystem repository used by Back up now. BackupTime is a local HH:MM
// daily schedule, or empty for manual only.
type Dataset struct {
	ID                 string    `json:"id"`
	OriginControllerID string    `json:"origin_controller_id,omitempty"`
	Name               string    `json:"name"`
	DeviceID           string    `json:"device_id"`
	Path               string    `json:"path"`
	Importance         string    `json:"importance"`
	RepositoryID       string    `json:"repository_id"`
	BackupTime         string    `json:"backup_time"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Copy is one recorded replica of a dataset.
type Copy struct {
	ID                 string    `json:"id"`
	OriginControllerID string    `json:"origin_controller_id,omitempty"`
	DatasetID          string    `json:"dataset_id"`
	Kind               string    `json:"kind"`
	Location           string    `json:"location"`
	LastVerified       string    `json:"last_verified"`
	Notes              string    `json:"notes"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Agent is an enrolled device agent. The credential itself is never returned.
type Agent struct {
	ID           string     `json:"id"`
	DeviceID     string     `json:"device_id,omitempty"`
	Hostname     string     `json:"hostname"`
	OS           string     `json:"os"`
	SerialNumber string     `json:"serial_number"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
	EnrolledAt   time.Time  `json:"enrolled_at"`
}

var (
	typeRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	priceRE    = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
	imeiRE     = regexp.MustCompile(`^[0-9]{14,16}$`)
	secretRE   = regexp.MustCompile(`^secret://[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
	userRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	importance = map[string]bool{"critical": true, "high": true, "normal": true, "low": true}
	copyKinds  = map[string]bool{"backup": true, "cloud": true, "cold-drive": true, "archive": true}
)

// ValidateUsername checks an admin username.
func ValidateUsername(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !userRE.MatchString(name) {
		return "", invalid("username must be 1-64 characters of letters, digits, dot, underscore, or hyphen")
	}
	return name, nil
}

// ValidateDevice normalizes d in place.
func ValidateDevice(d *Device) error {
	if d == nil {
		return invalid("device is required")
	}
	var err error
	if d.Name, err = cleanText(d.Name, 200, false); err != nil || d.Name == "" {
		return invalid("name is required (max 200 characters)")
	}
	d.Type = strings.ToLower(strings.TrimSpace(d.Type))
	if d.Type == "" {
		d.Type = "other"
	}
	if !typeRE.MatchString(d.Type) {
		return invalid("type must be a short slug such as pc, laptop, phone, nas, or server")
	}
	for _, field := range []*string{&d.Manufacturer, &d.Model, &d.Vendor, &d.InsuranceProvider} {
		if *field, err = cleanText(*field, 200, true); err != nil {
			return invalid("text field is too long or contains control characters")
		}
	}
	if d.Notes, err = cleanText(d.Notes, 8000, true); err != nil {
		return invalid("notes are too long or contain control characters")
	}
	d.SerialNumber = NormalizeSerial(d.SerialNumber)
	if utf8.RuneCountInString(d.SerialNumber) > 128 {
		return invalid("serial number is too long")
	}
	d.IMEI = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, strings.TrimSpace(d.IMEI))
	if d.IMEI != "" && !imeiRE.MatchString(d.IMEI) {
		return invalid("imei must be 14 to 16 digits")
	}
	macs := make([]string, 0, len(d.MACAddresses))
	seen := map[string]bool{}
	for _, m := range d.MACAddresses {
		if strings.TrimSpace(m) == "" {
			continue
		}
		norm, err := NormalizeMAC(m)
		if err != nil {
			return invalid("mac address " + strings.TrimSpace(m) + " is not valid")
		}
		if !seen[norm] {
			seen[norm] = true
			macs = append(macs, norm)
		}
	}
	d.MACAddresses = macs
	if len(d.OtherIdentifiers) > 32 {
		return invalid("too many other identifiers")
	}
	ids := make([]Identifier, 0, len(d.OtherIdentifiers))
	for _, idn := range d.OtherIdentifiers {
		idn.Name, err = cleanText(idn.Name, 64, false)
		if err != nil || idn.Name == "" {
			return invalid("identifier name is required")
		}
		idn.Value, err = cleanText(idn.Value, 200, false)
		if err != nil || idn.Value == "" {
			return invalid("identifier value is required")
		}
		ids = append(ids, idn)
	}
	d.OtherIdentifiers = ids
	for _, field := range []*string{&d.PurchaseDate, &d.WarrantyEnd, &d.InsuranceEnd} {
		if err := optionalDate(field); err != nil {
			return err
		}
	}
	d.Price = strings.TrimSpace(d.Price)
	if d.Price != "" && !priceRE.MatchString(d.Price) {
		return invalid("price must be a number with up to two decimal places")
	}
	d.Currency = strings.ToUpper(strings.TrimSpace(d.Currency))
	if d.Currency == "" && d.Price != "" {
		d.Currency = "USD"
	}
	if d.Currency != "" && !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(d.Currency) {
		return invalid("currency must be a 3-letter code")
	}
	d.PolicyNumber = strings.TrimSpace(d.PolicyNumber)
	if strings.HasPrefix(d.PolicyNumber, "secret://") {
		if !secretRE.MatchString(d.PolicyNumber) {
			return invalid("policy number secret reference must look like secret://name")
		}
	} else if utf8.RuneCountInString(d.PolicyNumber) > 200 {
		return invalid("policy number is too long")
	}
	if d.MACAddresses == nil {
		d.MACAddresses = []string{}
	}
	if d.OtherIdentifiers == nil {
		d.OtherIdentifiers = []Identifier{}
	}
	return nil
}

// ValidateDataset normalizes a dataset.
func ValidateDataset(d *Dataset) error {
	if d == nil {
		return invalid("dataset is required")
	}
	var err error
	if d.Name, err = cleanText(d.Name, 200, false); err != nil || d.Name == "" {
		return invalid("dataset name is required")
	}
	if strings.TrimSpace(d.DeviceID) == "" {
		return invalid("dataset device is required")
	}
	if d.Path, err = cleanText(d.Path, 1000, false); err != nil || d.Path == "" {
		return invalid("dataset path is required")
	}
	d.Importance = strings.ToLower(strings.TrimSpace(d.Importance))
	if d.Importance == "" {
		d.Importance = "normal"
	}
	if !importance[d.Importance] {
		return invalid("importance must be critical, high, normal, or low")
	}
	d.RepositoryID = strings.TrimSpace(d.RepositoryID)
	if utf8.RuneCountInString(d.RepositoryID) > 64 {
		return invalid("repository id is too long")
	}
	d.BackupTime = strings.TrimSpace(d.BackupTime)
	if d.BackupTime != "" && !regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`).MatchString(d.BackupTime) {
		return invalid("backup time must be HH:MM in 24-hour form")
	}
	return nil
}

// ValidateCopy normalizes a dataset copy.
func ValidateCopy(c *Copy) error {
	if c == nil {
		return invalid("copy is required")
	}
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	if !copyKinds[c.Kind] {
		return invalid("copy kind must be backup, cloud, cold-drive, or archive")
	}
	var err error
	if c.Location, err = cleanText(c.Location, 500, false); err != nil || c.Location == "" {
		return invalid("copy location is required")
	}
	if c.Notes, err = cleanText(c.Notes, 2000, true); err != nil {
		return invalid("copy notes are too long")
	}
	if err := optionalDate(&c.LastVerified); err != nil {
		return err
	}
	return nil
}

// Warnings reports warranty and insurance dates that have expired or end within 30 days.
func Warnings(warrantyEnd, insuranceEnd string, now time.Time) []Warning {
	var out []Warning
	if w, ok := dateWarning("warranty", warrantyEnd, now); ok {
		out = append(out, w)
	}
	if w, ok := dateWarning("insurance", insuranceEnd, now); ok {
		out = append(out, w)
	}
	if out == nil {
		out = []Warning{}
	}
	return out
}

func dateWarning(kind, end string, now time.Time) (Warning, bool) {
	end = strings.TrimSpace(end)
	if end == "" {
		return Warning{}, false
	}
	e, err := time.Parse("2006-01-02", end)
	if err != nil {
		return Warning{}, false
	}
	ey, em, ed := e.Date()
	ty, tm, td := now.Date()
	eUTC := time.Date(ey, em, ed, 0, 0, 0, 0, time.UTC)
	tUTC := time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC)
	days := int(eUTC.Sub(tUTC) / (24 * time.Hour))
	if days > 30 {
		return Warning{}, false
	}
	status := "ending"
	if days < 0 {
		status = "expired"
	}
	return Warning{Kind: kind, Status: status, Days: days, Date: end}, true
}

// NormalizeSerial trims a BIOS serial and treats OEM placeholders as empty.
func NormalizeSerial(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "none", "default string", "to be filled by o.e.m.", "to be filled by o.e.m",
		"system serial number", "not specified", "not available", "invalid", "0", "123456789":
		return ""
	default:
		return s
	}
}

// NormalizeMAC accepts colon, dash, or bare hex and returns lowercase colon form.
func NormalizeMAC(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(":", "", "-", "", ".", "").Replace(s)
	if len(s) != 12 {
		return "", errors.New("mac length")
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", errors.New("mac hex")
		}
	}
	return s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:12], nil
}

func optionalDate(field *string) error {
	*field = strings.TrimSpace(*field)
	if *field == "" {
		return nil
	}
	if _, err := time.Parse("2006-01-02", *field); err != nil {
		return invalid("dates must be YYYY-MM-DD")
	}
	return nil
}

func cleanText(s string, max int, allowEmpty bool) (string, error) {
	s = strings.TrimSpace(s)
	if !allowEmpty && s == "" {
		return "", errors.New("empty")
	}
	if utf8.RuneCountInString(s) > max {
		return "", errors.New("long")
	}
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return "", errors.New("control")
		}
	}
	return s, nil
}

// MustJSON returns JSON for a value or "null".
func MustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}
