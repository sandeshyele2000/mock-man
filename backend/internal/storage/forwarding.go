package storage

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The tracked example keeps clean checkouts buildable. servers.json is an
// optional, ignored catalog embedded only when present at build time.
//
//go:embed servers*.json
var serverFiles embed.FS

type ForwardServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type ForwardingSettings struct {
	CommonProjectID string          `json:"commonProjectId"`
	Servers         []ForwardServer `json:"servers"`
	SelectedURL     string          `json:"selectedUrl"`
}

type forwardingSetting struct {
	CommonProjectID string
	ID              bool
	SelectedURL     string
}

func (forwardingSetting) TableName() string { return "forwarding_settings" }

func ForwardServers() []ForwardServer {
	servers := []ForwardServer{}
	catalog, err := serverFiles.ReadFile("servers.json")
	if err != nil {
		return servers
	}
	if json.Unmarshal(catalog, &servers) != nil || servers == nil {
		return []ForwardServer{}
	}
	return servers
}

func (s *Store) Forwarding(ctx context.Context) (ForwardingSettings, error) {
	settings := ForwardingSettings{Servers: ForwardServers()}
	var row forwardingSetting
	err := s.DB.WithContext(ctx).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return settings, nil
	}
	settings.SelectedURL = row.SelectedURL
	settings.CommonProjectID = row.CommonProjectID
	return settings, err
}

func ValidForwardServer(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 2048 || strings.TrimSpace(value) != value {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" && parsed.User == nil && parsed.Fragment == ""
}

func (s *Store) SetForwarding(ctx context.Context, selectedURL string) error {
	if !ValidForwardServer(selectedURL) {
		return errors.New("enter an absolute HTTP or HTTPS server URL without credentials or a fragment")
	}
	row := forwardingSetting{ID: true, SelectedURL: selectedURL}
	return s.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"selected_url"})}).Create(&row).Error
}

func (s *Store) SetCommonProject(ctx context.Context, project string) error {
	if project != "" {
		var count int64
		if err := s.DB.WithContext(ctx).Table("projects").Where("id = ?", project).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return errors.New("common project does not exist")
		}
	}
	row := forwardingSetting{ID: true, CommonProjectID: project}
	return s.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"common_project_id"})}).Create(&row).Error
}
