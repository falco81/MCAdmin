package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestAliases(t *testing.T) {
	conf := "# x\nhost=a.example.net\nminecraft_dir=/opt/m\nweb_port=8090\n"
	host, l := stateNames(conf)
	if host != "a.example.net" || len(l) != 0 {
		t.Fatal(host, l)
	}
	l, err := changeAliases(host, l, "add", []string{"MC.example.net", "b.example.net", "mc.example.net"})
	if err != nil || !slices.Equal(l, []string{"mc.example.net", "b.example.net"}) {
		t.Fatal(l, err)
	}
	conf = setStateAliases(setStateAliases(conf, l), l)
	if _, got := stateNames(conf); !slices.Equal(got, l) || strings.Count(conf, "aliases=") != 1 {
		t.Fatal(conf)
	}
	if _, got := stateNames("aliases=x.net\\ y.net\n"); len(got) != 2 { // written by the installer
		t.Fatal(got)
	}
	for _, bad := range []string{"a.example.net", "x;y", "-a", "a..b", "x y", "a_b", ""} {
		if _, err := changeAliases(host, nil, "add", []string{bad}); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if _, err := changeAliases(host, l, "remove", []string{"other.net"}); err == nil {
		t.Error("an unknown alias must be refused")
	}
	b, err := os.ReadFile("../deploy/nginx.conf.in")
	if err != nil {
		t.Fatal(err)
	}
	site := strings.ReplaceAll(string(b), "@HOSTNAME@", host)
	with, n := setSiteNames(site, host, l)
	if n != 2 || strings.Count(with, "server_name a.example.net mc.example.net b.example.net;") != 2 {
		t.Fatal(with)
	}
	if back, _ := setSiteNames(with, host, nil); back != site {
		t.Error("removing all aliases must give the original file")
	}
}
