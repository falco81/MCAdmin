package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The command alias: more names of the web interface beside the main one. nginx answers to all of them
// with the same certificate. The names are kept in install.conf, so that upgrades use them too.

const (
	installState = "/etc/MCAdmin/install.conf"
	nginxSite    = "/etc/nginx/conf.d/MCAdmin.conf"
	nginxSum     = "/etc/MCAdmin/.generated-MCAdmin.conf" // tells the installer that nobody has edited the file
	webCert      = "/etc/MCAdmin/tls/server.crt"
)

var aliasForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// stateNames reads the main name and the aliases from install.conf.
func stateNames(conf string) (host string, aliases []string) {
	plain := strings.NewReplacer(`\ `, " ", "'", "", `"`, "")
	for _, l := range strings.Split(conf, "\n") {
		if v, ok := strings.CutPrefix(l, "host="); ok {
			host = plain.Replace(v)
		} else if v, ok := strings.CutPrefix(l, "aliases="); ok {
			aliases = strings.Fields(plain.Replace(v))
		}
	}
	return host, aliases
}

func setStateAliases(conf string, aliases []string) string {
	lines := slices.DeleteFunc(strings.Split(strings.TrimRight(conf, "\n"), "\n"), func(l string) bool { return strings.HasPrefix(l, "aliases=") })
	return strings.Join(append(lines, "aliases='"+strings.Join(aliases, " ")+"'"), "\n") + "\n"
}

// setSiteNames changes the names in every server of the site that belongs to the main name.
func setSiteNames(site, host string, aliases []string) (string, int) {
	n, line := 0, regexp.MustCompile(`(?m)^([ \t]*server_name[ \t]+)`+regexp.QuoteMeta(host)+`([ \t]+[^;\n]*)?;`)
	return line.ReplaceAllStringFunc(site, func(l string) string {
		n++
		return line.FindStringSubmatch(l)[1] + strings.Join(append([]string{host}, aliases...), " ") + ";"
	}), n
}

func changeAliases(host string, now []string, action string, names []string) ([]string, error) {
	out := slices.Clone(now)
	for _, a := range names {
		a = strings.ToLower(a)
		switch at := slices.Index(out, a); {
		case len(a) > 253 || !aliasForm.MatchString(a):
			return nil, fmt.Errorf("%q is not a host name", a)
		case a == host:
			return nil, fmt.Errorf("%s is the main address", a)
		case action == "add" && at < 0:
			out = append(out, a)
		case action == "remove" && at < 0:
			return nil, fmt.Errorf("%s is not an alias", a)
		case action == "remove":
			out = slices.Delete(out, at, at+1)
		}
	}
	return out, nil
}

func runAlias(args []string) error {
	if len(args) == 1 || len(args) > 1 && args[0] != "add" && args[0] != "remove" {
		return errors.New("usage: mcadmin alias [add|remove NAME...]")
	}
	conf, err := os.ReadFile(installState)
	if err != nil {
		return err
	}
	host, aliases := stateNames(string(conf))
	if host == "" {
		return fmt.Errorf("%s does not contain the web address", installState)
	}
	if len(args) > 0 {
		if os.Getuid() != 0 {
			return errors.New("aliases must be changed as root")
		}
		if aliases, err = changeAliases(host, aliases, args[0], args[1:]); err != nil {
			return err
		}
		if err := writeAliases(string(conf), host, aliases); err != nil {
			return err
		}
	}
	fmt.Println("https://" + host + "/")
	for _, a := range aliases {
		fmt.Println("https://" + a + "/")
	}
	if b, err := os.ReadFile(webCert); err == nil {
		if p, _ := pem.Decode(b); p != nil {
			if c, err := x509.ParseCertificate(p.Bytes); err == nil {
				for _, a := range append([]string{host}, aliases...) {
					if c.VerifyHostname(a) != nil {
						fmt.Fprintf(os.Stderr, "Warning: the certificate %s is not valid for %s, browsers will complain\n", webCert, a)
					}
				}
			}
		}
	}
	return nil
}

// writeAliases changes nginx first and returns everything back when nginx refuses it.
func writeAliases(conf, host string, aliases []string) error {
	old, err := os.ReadFile(nginxSite)
	if err != nil {
		return err
	}
	site, n := setSiteNames(string(old), host, aliases)
	if n == 0 {
		return fmt.Errorf("%s has no line \"server_name %s\", add the names there by hand", nginxSite, host)
	}
	sum := func(b string) string { return fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(b)), nginxSite) }
	before, _ := os.ReadFile(nginxSum)
	generated := string(before) == sum(string(old))
	write := func(site, conf, sum string) error {
		err := os.WriteFile(nginxSite, []byte(site), 0644)
		if err == nil {
			err = os.WriteFile(installState, []byte(conf), 0644)
		}
		if err == nil && generated { // a file edited by hand stays marked as such
			err = os.WriteFile(nginxSum, []byte(sum), 0644)
		}
		return err
	}
	err = write(site, setStateAliases(conf, aliases), sum(site))
	for _, c := range [][]string{{"nginx", "-t", "-q"}, {"systemctl", "reload", "nginx"}} {
		if err == nil {
			if b, e := exec.Command(c[0], c[1:]...).CombinedOutput(); e != nil {
				err = fmt.Errorf("%s: %s", filepath.Base(c[0]), strings.TrimSpace(string(b)+" "+e.Error()))
			}
		}
	}
	if err != nil {
		if e := write(string(old), conf, string(before)); e != nil {
			return fmt.Errorf("%w; the previous files could not be returned: %v", err, e)
		}
		return fmt.Errorf("nothing was changed: %w", err)
	}
	return nil
}
