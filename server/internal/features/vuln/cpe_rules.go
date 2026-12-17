package vuln

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

// CPERule : rapproche un logiciel installé (nom affiché) d'un produit NVD.
// Pattern : motif du nom (* = n'importe quelle suite), insensible à la casse.
type CPERule struct {
	Pattern  string `json:"pattern"`
	CPE      string `json:"cpe"`       // vendor:product
	WingetID string `json:"winget_id"` // mise à jour proposée par winget, facultatif
}

// DefaultCPERules : logiciels Windows courants (ordre = priorité, la première règle gagne).
var DefaultCPERules = []CPERule{
	{"Mozilla Firefox ESR*", "mozilla:firefox_esr", "Mozilla.Firefox.ESR"},
	{"Mozilla Firefox*", "mozilla:firefox", "Mozilla.Firefox"},
	{"Mozilla Thunderbird*", "mozilla:thunderbird", "Mozilla.Thunderbird"},
	{"Google Chrome", "google:chrome", "Google.Chrome"},
	{"Microsoft Edge", "microsoft:edge_chromium", "Microsoft.Edge"},
	{"Opera Stable*", "opera:opera_browser", "Opera.Opera"},
	{"7-Zip*", "7-zip:7-zip", "7zip.7zip"},
	{"WinRAR*", "rarlab:winrar", "RARLab.WinRAR"},
	{"Notepad++*", "notepad-plus-plus:notepad\\+\\+", "Notepad++.Notepad++"},
	{"VLC media player", "videolan:vlc_media_player", "VideoLAN.VLC"},
	{"Adobe Acrobat Reader*", "adobe:acrobat_reader_dc", "Adobe.Acrobat.Reader.64-bit"},
	{"Adobe Acrobat (64-bit)", "adobe:acrobat_dc", ""},
	{"Foxit PDF Reader*", "foxit:pdf_reader", "Foxit.FoxitReader"},
	{"PDFCreator*", "pdfforge:pdfcreator", ""},
	{"LibreOffice*", "libreoffice:libreoffice", "TheDocumentFoundation.LibreOffice"},
	{"OpenOffice*", "apache:openoffice", "Apache.OpenOffice"},
	{"GIMP*", "gimp:gimp", "GIMP.GIMP"},
	{"Inkscape*", "inkscape:inkscape", "Inkscape.Inkscape"},
	{"Audacity*", "audacityteam:audacity", "Audacity.Audacity"},
	{"IrfanView*", "irfanview:irfanview", ""},
	{"OBS Studio", "obsproject:obs_studio", "OBSProject.OBSStudio"},
	{"PuTTY*", "putty:putty", "PuTTY.PuTTY"},
	{"WinSCP*", "winscp:winscp", "WinSCP.WinSCP"},
	{"FileZilla*", "filezilla-project:filezilla_client", "TimKosse.FileZilla.Client"},
	{"KeePass Password Safe*", "keepass:keepass", "DominikReichl.KeePass"},
	{"KeePassXC", "keepassxc:keepassxc", "KeePassXCTeam.KeePassXC"},
	{"Wireshark*", "wireshark:wireshark", "WiresharkFoundation.Wireshark"},
	{"Git", "git-scm:git", "Git.Git"},
	{"Node.js", "nodejs:node.js", "OpenJS.NodeJS"},
	{"Microsoft Visual Studio Code*", "microsoft:visual_studio_code", "Microsoft.VisualStudioCode"},
	{"PowerShell 7*", "microsoft:powershell", "Microsoft.PowerShell"},
	{"TeamViewer*", "teamviewer:teamviewer", "TeamViewer.TeamViewer"},
	{"AnyDesk*", "anydesk:anydesk", "AnyDesk.AnyDesk"},
	{"RustDesk*", "rustdesk:rustdesk", "RustDesk.RustDesk"},
	{"mRemoteNG*", "mremoteng:mremoteng", "mRemoteNG.mRemoteNG"},
	{"Oracle VirtualBox*", "oracle:vm_virtualbox", "Oracle.VirtualBox"},
	{"VMware Workstation*", "vmware:workstation", ""},
	{"Docker Desktop", "docker:desktop", "Docker.DockerDesktop"},
	{"OpenVPN*", "openvpn:openvpn", "OpenVPNTechnologies.OpenVPN"},
	{"Tailscale", "tailscale:tailscale", "tailscale.tailscale"},
	{"Slack*", "slack:slack", "SlackTechnologies.Slack"},
	{"Zoom Workplace*", "zoom:workplace_desktop", "Zoom.Zoom"},
	{"Greenshot*", "getgreenshot:greenshot", "Greenshot.Greenshot"},
}

// cpeRules : règles enregistrées (« vuln.cpe_rules ») ou règles par défaut.
func (f *feature) cpeRules(ctx context.Context) []CPERule {
	var raw []byte
	if err := f.d.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='vuln.cpe_rules'`).Scan(&raw); err == nil {
		var rules []CPERule
		if json.Unmarshal(raw, &rules) == nil {
			return rules
		}
	}
	return DefaultCPERules
}

var cpeName = regexp.MustCompile(`^[a-z0-9_\-.~+\\]+:[a-z0-9_\-.~+\\]+$`)

// compileRules prépare les motifs ; une règle invalide est ignorée.
func compileRules(rules []CPERule) []compiledRule {
	var out []compiledRule
	for _, r := range rules {
		p := strings.TrimSpace(r.Pattern)
		if p == "" || !cpeName.MatchString(r.CPE) {
			continue
		}
		re, err := regexp.Compile(`(?i)^` + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, `.*`) + `$`)
		if err != nil {
			continue
		}
		out = append(out, compiledRule{CPERule: r, re: re})
	}
	return out
}

type compiledRule struct {
	CPERule
	re *regexp.Regexp
}

// MatchRule : première règle qui correspond au nom du logiciel.
func MatchRule(rules []compiledRule, name string) (CPERule, bool) {
	name = strings.TrimSpace(name)
	for _, r := range rules {
		if r.re.MatchString(name) {
			return r.CPERule, true
		}
	}
	return CPERule{}, false
}
