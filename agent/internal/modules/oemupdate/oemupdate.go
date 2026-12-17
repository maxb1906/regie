// Package oemupdate (1.5) : pilotes et BIOS par l'outil du constructeur
// (Dell Command Update, HP Image Assistant, Lenovo System Update) : détection,
// installation de l'outil (winget), analyse et installation sans redémarrage forcé.
package oemupdate

import (
	"encoding/json"
	"encoding/xml"
	"strings"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleOEM, handle)
}

// Tool : outil d'un constructeur.
type Tool struct {
	Name     string
	WingetID string
}

// Tools : outil par constructeur.
var Tools = map[string]Tool{
	"dell":   {"Dell Command Update", "Dell.CommandUpdate"},
	"hp":     {"HP Image Assistant", "HP.ImageAssistant"},
	"lenovo": {"Lenovo System Update", "Lenovo.SystemUpdate"},
}

// VendorOf : constructeur reconnu d'après Win32_ComputerSystem.Manufacturer.
func VendorOf(manufacturer string) string {
	m := strings.ToLower(manufacturer)
	switch {
	case strings.Contains(m, "dell"):
		return "dell"
	case strings.Contains(m, "hewlett") || m == "hp" || strings.HasPrefix(m, "hp "):
		return "hp"
	case strings.Contains(m, "lenovo"):
		return "lenovo"
	}
	return ""
}

// ParseDCUReport lit DCUApplicableUpdates.xml (rapport de « dcu-cli /scan -report »).
func ParseDCUReport(data []byte) ([]proto.OEMUpdate, error) {
	var doc struct {
		Updates []struct {
			Name     string `xml:"name"`
			Version  string `xml:"version"`
			Type     string `xml:"type"`
			Category string `xml:"category"`
			Urgency  string `xml:"urgency"`
		} `xml:"update"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := []proto.OEMUpdate{}
	for _, u := range doc.Updates {
		cat := u.Type
		if u.Category != "" && !strings.EqualFold(u.Category, u.Type) {
			cat = strings.TrimSpace(u.Type + " · " + u.Category)
		}
		out = append(out, proto.OEMUpdate{Name: strings.TrimSpace(u.Name), Version: strings.TrimSpace(u.Version), Category: cat, Urgency: u.Urgency})
	}
	return out, nil
}

// ParseHPIAReport lit le rapport JSON d'HP Image Assistant (tableau « Recommendations »).
func ParseHPIAReport(data []byte) ([]proto.OEMUpdate, error) {
	var doc struct {
		HPIA struct {
			Recommendations []struct {
				TargetComponent     string `json:"TargetComponent"`
				Name                string `json:"Name"`
				RecommendationValue string `json:"RecommendationValue"`
				ReferenceVersion    string `json:"ReferenceVersion"`
				Solution            struct {
					Softpaq struct {
						Name    string `json:"Name"`
						Version string `json:"Version"`
					} `json:"Softpaq"`
				} `json:"Solution"`
			} `json:"Recommendations"`
		} `json:"HPIA"`
	}
	data = []byte(strings.TrimPrefix(string(data), "\uFEFF"))
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := []proto.OEMUpdate{}
	for _, r := range doc.HPIA.Recommendations {
		name, ver := r.Solution.Softpaq.Name, r.Solution.Softpaq.Version
		if name == "" {
			name = r.Name
		}
		if ver == "" {
			ver = r.ReferenceVersion
		}
		out = append(out, proto.OEMUpdate{Name: name, Version: ver, Category: r.TargetComponent, Urgency: r.RecommendationValue})
	}
	return out, nil
}
