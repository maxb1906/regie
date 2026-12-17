//go:build !windows

package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	register(proto.ProviderService, serviceProvider{})
	register(proto.ProviderLocalUser, userProvider{})
	register(proto.ProviderLocalGroup, groupProvider{})
	register(proto.ProviderAdminPassword, adminPasswordProvider{})
	register(proto.ProviderScheduledTask, cronProvider{})
	register(proto.ProviderPrinter, printerProvider{})
	if runtime.GOOS == "linux" {
		register(proto.ProviderFirewall, firewallProvider{})
	}
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)

func checkName(kind, s string) error {
	if !safeName.MatchString(s) || strings.HasPrefix(s, "-") {
		return fmt.Errorf("%s invalide : %q", kind, s)
	}
	return nil
}

func run(ctx context.Context, name string, args ...string) error {
	r, err := platform.Run(ctx, name, args...)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return fmt.Errorf("%s : %s", name, strings.TrimSpace(r.Output))
	}
	return nil
}

func output(ctx context.Context, name string, args ...string) string {
	r, _ := platform.Run(ctx, name, args...)
	return strings.TrimSpace(r.Output)
}

// ---------- service ----------

type serviceProvider struct{}

func (serviceProvider) state(ctx context.Context, name string) (string, string) {
	if runtime.GOOS == "darwin" {
		st := "stopped"
		if strings.Contains(output(ctx, "launchctl", "print", "system/"+name), "state = running") {
			st = "running"
		}
		startup := "auto"
		if strings.Contains(output(ctx, "launchctl", "print-disabled", "system"), `"`+name+`" => disabled`) ||
			strings.Contains(output(ctx, "launchctl", "print-disabled", "system"), `"`+name+`" => true`) {
			startup = "disabled"
		}
		return st, startup
	}
	st := "stopped"
	if output(ctx, "systemctl", "is-active", "--", name) == "active" {
		st = "running"
	}
	startup := "manual"
	switch output(ctx, "systemctl", "is-enabled", "--", name) {
	case "enabled", "enabled-runtime", "alias":
		startup = "auto"
	case "masked", "masked-runtime":
		startup = "disabled"
	}
	return st, startup
}

func (s serviceProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.ServiceParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	if err := checkName("service", p.Name); err != nil {
		return false, nil, err
	}
	st, startup := s.state(ctx, p.Name)
	ok := (p.State == "" || p.State == st) && (p.Startup == "" || p.Startup == startup)
	return ok, map[string]string{"state": st, "startup": startup}, nil
}

func (serviceProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	var p proto.ServiceParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		target := "system/" + p.Name
		switch p.Startup {
		case "disabled":
			_ = run(ctx, "launchctl", "disable", target)
		case "auto", "manual":
			_ = run(ctx, "launchctl", "enable", target)
		}
		switch p.State {
		case "running":
			return run(ctx, "launchctl", "kickstart", target)
		case "stopped":
			return run(ctx, "launchctl", "kill", "TERM", target)
		}
		return nil
	}
	switch p.Startup {
	case "auto":
		_ = run(ctx, "systemctl", "unmask", "--", p.Name)
		if err := run(ctx, "systemctl", "enable", "--", p.Name); err != nil {
			return err
		}
	case "manual":
		_ = run(ctx, "systemctl", "unmask", "--", p.Name)
		if err := run(ctx, "systemctl", "disable", "--", p.Name); err != nil {
			return err
		}
	case "disabled":
		_ = run(ctx, "systemctl", "disable", "--", p.Name)
		if err := run(ctx, "systemctl", "mask", "--", p.Name); err != nil {
			return err
		}
	}
	switch p.State {
	case "running":
		return run(ctx, "systemctl", "start", "--", p.Name)
	case "stopped":
		return run(ctx, "systemctl", "stop", "--", p.Name)
	}
	return nil
}

// ---------- utilisateurs ----------

func userExists(ctx context.Context, name string) bool {
	r, err := platform.Run(ctx, "id", "-u", name)
	return err == nil && r.ExitCode == 0
}

func setPassword(ctx context.Context, name, pw string) error {
	if runtime.GOOS == "darwin" {
		// dscl n'accepte le mot de passe qu'en argument.
		return run(ctx, "dscl", ".", "-passwd", "/Users/"+name, pw)
	}
	r, err := platform.RunWith(ctx, platform.RunOptions{Stdin: strings.NewReader(name + ":" + pw + "\n")}, "chpasswd")
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return errors.New("chpasswd : " + strings.TrimSpace(r.Output))
	}
	return nil
}

func userDisabled(ctx context.Context, name string) bool {
	if runtime.GOOS == "darwin" {
		return strings.Contains(output(ctx, "pwpolicy", "-u", name, "-authentication-allowed"), "disabled")
	}
	f := strings.Fields(output(ctx, "passwd", "-S", name))
	return len(f) > 1 && (f[1] == "L" || f[1] == "LK")
}

func fullName(ctx context.Context, name string) string {
	if runtime.GOOS == "darwin" {
		_, v, _ := strings.Cut(output(ctx, "dscl", ".", "-read", "/Users/"+name, "RealName"), ":")
		return strings.TrimSpace(v)
	}
	f := strings.Split(output(ctx, "getent", "passwd", name), ":")
	if len(f) > 4 {
		g, _, _ := strings.Cut(f[4], ",")
		return g
	}
	return ""
}

type userProvider struct{}

func (userProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.LocalUserParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	if err := checkName("compte", p.Name); err != nil {
		return false, nil, err
	}
	exists := userExists(ctx, p.Name)
	if ensureOf(p.Ensure) == "absent" {
		return !exists, map[string]any{"exists": exists}, nil
	}
	if !exists {
		return false, map[string]any{"exists": false}, nil
	}
	dis, fn := userDisabled(ctx, p.Name), fullName(ctx, p.Name)
	ok := dis == p.Disabled && (p.FullName == "" || p.FullName == fn)
	return ok, map[string]any{"exists": true, "disabled": dis, "full_name": fn}, nil
}

func (userProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	var p proto.LocalUserParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	exists := userExists(ctx, p.Name)
	if ensureOf(p.Ensure) == "absent" {
		if !exists {
			return nil
		}
		if runtime.GOOS == "darwin" {
			return run(ctx, "sysadminctl", "-deleteUser", p.Name)
		}
		return run(ctx, "userdel", "-r", p.Name)
	}
	if !exists {
		if p.Password == "" {
			return errors.New("mot de passe obligatoire pour créer le compte")
		}
		if runtime.GOOS == "darwin" {
			if err := run(ctx, "sysadminctl", "-addUser", p.Name, "-fullName", p.FullName, "-password", p.Password); err != nil {
				return err
			}
		} else {
			if err := run(ctx, "useradd", "-m", "-c", p.FullName, "-s", "/bin/bash", p.Name); err != nil {
				return err
			}
			if err := setPassword(ctx, p.Name, p.Password); err != nil {
				return err
			}
		}
	} else if p.FullName != "" {
		if runtime.GOOS == "darwin" {
			_ = run(ctx, "dscl", ".", "-create", "/Users/"+p.Name, "RealName", p.FullName)
		} else {
			_ = run(ctx, "usermod", "-c", p.FullName, p.Name)
		}
	}
	if runtime.GOOS == "darwin" {
		if p.Disabled {
			return run(ctx, "pwpolicy", "-u", p.Name, "-disableuser")
		}
		return run(ctx, "pwpolicy", "-u", p.Name, "-enableuser")
	}
	if p.Disabled {
		return run(ctx, "usermod", "-L", p.Name)
	}
	return run(ctx, "usermod", "-U", p.Name)
}

// ---------- groupes ----------

func groupMembers(ctx context.Context, group string) ([]string, error) {
	if runtime.GOOS == "darwin" {
		r, err := platform.Run(ctx, "dscl", ".", "-read", "/Groups/"+group, "GroupMembership")
		if err != nil || r.ExitCode != 0 {
			if strings.Contains(r.Output, "No such key") {
				return []string{}, nil
			}
			return nil, fmt.Errorf("groupe introuvable : %s", group)
		}
		_, list, _ := strings.Cut(r.Output, ":")
		return strings.Fields(list), nil
	}
	line := output(ctx, "getent", "group", group)
	f := strings.Split(line, ":")
	if len(f) < 4 {
		return nil, fmt.Errorf("groupe introuvable : %s", group)
	}
	if f[3] == "" {
		return []string{}, nil
	}
	return strings.Split(f[3], ","), nil
}

type groupProvider struct{}

func (groupProvider) diff(ctx context.Context, p proto.LocalGroupParams) (members, missing, extra []string, err error) {
	if err = checkName("groupe", p.Group); err != nil {
		return
	}
	for _, m := range p.Members {
		if err = checkName("membre", m); err != nil {
			return
		}
	}
	members, err = groupMembers(ctx, p.Group)
	if err != nil {
		return
	}
	missing, extra = []string{}, []string{}
	for _, m := range p.Members {
		if !slices.Contains(members, m) {
			missing = append(missing, m)
		}
	}
	if p.Mode == "exact" {
		for _, m := range members {
			if !slices.Contains(p.Members, m) {
				extra = append(extra, m)
			}
		}
	}
	return
}

func (g groupProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.LocalGroupParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	members, missing, extra, err := g.diff(ctx, p)
	if err != nil {
		return false, nil, err
	}
	return len(missing) == 0 && len(extra) == 0, map[string]any{"members": members, "missing": missing, "extra": extra}, nil
}

func (g groupProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	var p proto.LocalGroupParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	_, missing, extra, err := g.diff(ctx, p)
	if err != nil {
		return err
	}
	for _, m := range missing {
		if runtime.GOOS == "darwin" {
			err = run(ctx, "dseditgroup", "-o", "edit", "-a", m, "-t", "user", p.Group)
		} else {
			err = run(ctx, "gpasswd", "-a", m, p.Group)
		}
		if err != nil {
			return err
		}
	}
	for _, m := range extra {
		if runtime.GOOS == "darwin" {
			err = run(ctx, "dseditgroup", "-o", "edit", "-d", m, "-t", "user", p.Group)
		} else {
			err = run(ctx, "gpasswd", "-d", m, p.Group)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ---------- mot de passe administrateur ----------

type adminPasswordProvider struct{}

func (adminPasswordProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.AdminPasswordParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	if err := checkName("compte", p.Account); err != nil {
		return false, nil, err
	}
	return false, map[string]any{"exists": userExists(ctx, p.Account)}, nil
}

func (adminPasswordProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	var p proto.AdminPasswordParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if err := checkName("compte", p.Account); err != nil {
		return err
	}
	if p.Password == "" {
		return errors.New("mot de passe manquant")
	}
	if !userExists(ctx, p.Account) {
		if runtime.GOOS == "darwin" {
			return run(ctx, "sysadminctl", "-addUser", p.Account, "-password", p.Password, "-admin")
		}
		admin := "sudo"
		if output(ctx, "getent", "group", "sudo") == "" {
			admin = "wheel"
		}
		if err := run(ctx, "useradd", "-m", "-G", admin, "-s", "/bin/bash", "-c", "Administrateur géré par Régie", p.Account); err != nil {
			return err
		}
	}
	return setPassword(ctx, p.Account, p.Password)
}

// ---------- tâches planifiées (cron) ----------

type cronProvider struct{}

func cronExpr(s string) (string, error) {
	switch {
	case s == "hourly":
		return "0 * * * *", nil
	case s == "onstart":
		return "@reboot", nil
	case strings.HasPrefix(s, "cron:"):
		e := strings.TrimSpace(strings.TrimPrefix(s, "cron:"))
		if len(strings.Fields(e)) != 5 || strings.ContainsAny(e, "\n\r") {
			return "", errors.New("expression cron invalide (5 champs)")
		}
		return e, nil
	case strings.HasPrefix(s, "daily "):
		var h, m int
		if _, err := fmt.Sscanf(strings.TrimPrefix(s, "daily "), "%d:%d", &h, &m); err != nil || h > 23 || m > 59 || h < 0 || m < 0 {
			return "", errors.New("heure invalide (daily HH:MM)")
		}
		return fmt.Sprintf("%d %d * * *", m, h), nil
	}
	return "", fmt.Errorf("planification non prise en charge : %s", s)
}

func (cronProvider) line(p proto.ScheduledTaskParams) (string, error) {
	if err := checkName("tâche", p.Name); err != nil {
		return "", err
	}
	expr, err := cronExpr(p.Schedule)
	if err != nil {
		return "", err
	}
	user := p.User
	if user == "" {
		user = "root"
	}
	if err := checkName("utilisateur", user); err != nil {
		return "", err
	}
	if strings.ContainsAny(p.Command, "\n\r") || strings.TrimSpace(p.Command) == "" {
		return "", errors.New("commande invalide")
	}
	return fmt.Sprintf("%s %s %s # regie:%s", expr, user, p.Command, p.Name), nil
}

// Linux : /etc/cron.d/regie-<nom> ; macOS : ligne marquée dans /etc/crontab.
func cronFile(name string) string {
	if runtime.GOOS == "darwin" {
		return "/etc/crontab"
	}
	return "/etc/cron.d/regie-" + strings.ReplaceAll(name, ".", "_")
}

func (c cronProvider) current(name string) string {
	b, err := os.ReadFile(cronFile(name))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasSuffix(l, "# regie:"+name) {
			return l
		}
	}
	return ""
}

func (c cronProvider) Check(_ context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.ScheduledTaskParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	cur := c.current(p.Name)
	if ensureOf(p.Ensure) == "absent" {
		return cur == "", map[string]any{"line": cur}, checkName("tâche", p.Name)
	}
	want, err := c.line(p)
	if err != nil {
		return false, nil, err
	}
	return cur == want, map[string]any{"line": cur}, nil
}

func (c cronProvider) Apply(_ context.Context, raw json.RawMessage) error {
	var p proto.ScheduledTaskParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	path := cronFile(p.Name)
	want := ""
	if ensureOf(p.Ensure) != "absent" {
		var err error
		if want, err = c.line(p); err != nil {
			return err
		}
	}
	if runtime.GOOS != "darwin" {
		if want == "" {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		return os.WriteFile(path, []byte("# Géré par Régie — ne pas modifier\nSHELL=/bin/sh\nPATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n"+want+"\n"), 0o644)
	}
	b, _ := os.ReadFile(path)
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if !strings.HasSuffix(l, "# regie:"+p.Name) && (l != "" || len(lines) > 0) {
			lines = append(lines, l)
		}
	}
	if want != "" {
		lines = append(lines, want)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// ---------- imprimantes (CUPS) ----------

type printerProvider struct{}

func printerURI(addr string) string {
	if strings.Contains(addr, "://") {
		return addr
	}
	return "ipp://" + addr + "/ipp/print"
}

func (printerProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	var p proto.PrinterParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil, err
	}
	if err := checkName("imprimante", p.Name); err != nil {
		return false, nil, err
	}
	r, _ := platform.Run(ctx, "lpstat", "-v", p.Name)
	exists := r.ExitCode == 0 && strings.Contains(r.Output, p.Name)
	_, uri, _ := strings.Cut(r.Output, ": ")
	uri = strings.TrimSpace(uri)
	if ensureOf(p.Ensure) == "absent" {
		return !exists, map[string]any{"exists": exists}, nil
	}
	ok := exists && (p.Address == "" || uri == printerURI(p.Address))
	return ok, map[string]any{"exists": exists, "uri": uri}, nil
}

func (printerProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	var p proto.PrinterParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if ensureOf(p.Ensure) == "absent" {
		return run(ctx, "lpadmin", "-x", p.Name)
	}
	if p.Address == "" {
		return errors.New("adresse obligatoire")
	}
	model := p.Driver
	if model == "" {
		model = "everywhere" // IPP Everywhere (sans pilote)
	}
	if err := run(ctx, "lpadmin", "-p", p.Name, "-E", "-v", printerURI(p.Address), "-m", model); err != nil {
		return err
	}
	if p.Default {
		return run(ctx, "lpadmin", "-d", p.Name)
	}
	return nil
}

// ---------- pare-feu (Linux : ufw ou firewalld) ----------

type firewallProvider struct{}

var portRe = regexp.MustCompile(`^\d{1,5}(-\d{1,5})?$`)

func (firewallProvider) parse(raw json.RawMessage) (proto.FirewallParams, error) {
	var p proto.FirewallParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if err := checkName("règle", p.Name); err != nil {
		return p, err
	}
	if !portRe.MatchString(p.Port) {
		return p, errors.New("port invalide")
	}
	if p.Protocol != "udp" {
		p.Protocol = "tcp"
	}
	if p.Action != "block" {
		p.Action = "allow"
	}
	return p, nil
}

func (f firewallProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	p, err := f.parse(raw)
	if err != nil {
		return false, nil, err
	}
	present := false
	switch {
	case platform.Has("ufw"):
		present = strings.Contains(output(ctx, "ufw", "status"), "# regie:"+p.Name)
	case platform.Has("firewall-cmd"):
		port := strings.ReplaceAll(p.Port, ":", "-") + "/" + p.Protocol
		if p.Action == "allow" {
			present = output(ctx, "firewall-cmd", "--permanent", "--query-port="+port) == "yes"
		} else {
			present = output(ctx, "firewall-cmd", "--permanent", "--query-rich-rule="+richRule(p)) == "yes"
		}
	default:
		return false, nil, errors.New("ni ufw ni firewalld n'est disponible")
	}
	if ensureOf(p.Ensure) == "absent" {
		return !present, map[string]any{"present": present}, nil
	}
	return present, map[string]any{"present": present}, nil
}

func richRule(p proto.FirewallParams) string {
	return fmt.Sprintf(`rule port port="%s" protocol="%s" reject`, p.Port, p.Protocol)
}

func (f firewallProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	p, err := f.parse(raw)
	if err != nil {
		return err
	}
	absent := ensureOf(p.Ensure) == "absent"
	if platform.Has("ufw") {
		port := strings.ReplaceAll(p.Port, "-", ":")
		args := []string{p.Action, "proto", p.Protocol, "to", "any", "port", port, "comment", "regie:" + p.Name}
		if p.Action == "block" {
			args[0] = "deny"
		}
		if absent {
			return run(ctx, "ufw", append([]string{"delete"}, args[:7]...)...)
		}
		return run(ctx, "ufw", args...)
	}
	port := p.Port + "/" + p.Protocol
	var op string
	switch {
	case p.Action == "allow" && absent:
		op = "--remove-port=" + port
	case p.Action == "allow":
		op = "--add-port=" + port
	case absent:
		op = "--remove-rich-rule=" + richRule(p)
	default:
		op = "--add-rich-rule=" + richRule(p)
	}
	if err := run(ctx, "firewall-cmd", "--permanent", op); err != nil {
		return err
	}
	return run(ctx, "firewall-cmd", "--reload")
}
