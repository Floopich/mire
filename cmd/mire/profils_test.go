package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/floopich/mire/internal/operator"
	"github.com/floopich/mire/internal/settings"
)

func TestProfilsExporterModifierImporterChoisir(t *testing.T) {
	d := t.TempDir()
	t.Cleanup(func() { operator.UseDir("") })
	var out bytes.Buffer
	if err := profiles([]string{"-donnees", d, "exporter", "telenet"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	// Tel quel, l'identifiant d'un profil fourni est refuse.
	if err := profiles([]string{"-donnees", d, "importer"}, bytes.NewReader(out.Bytes()), io.Discard); err == nil {
		t.Error("un profil fourni a été remplacé")
	}
	mien := strings.Replace(out.String(), `"id": "telenet"`, `"id": "mon-reseau"`, 1)
	env := func(k string) string {
		return map[string]string{"MIRE_DONNEES": d, "MIRE_PROFIL": "mon-reseau"}[k]
	}
	if _, err := parseConfig("mire", nil, env, io.Discard); err == nil {
		t.Error("profil absent accepté")
	}
	if err := profiles([]string{"-donnees", d, "importer"}, strings.NewReader(mien), io.Discard); err != nil {
		t.Fatal(err)
	}
	c, err := parseConfig("mire", nil, env, io.Discard)
	if err != nil || c.Forced[settings.Profile] != "mon-reseau" {
		t.Errorf("%v, %v", c.Forced, err)
	}
	out.Reset()
	if err := profiles([]string{"-donnees", d}, nil, &out); err != nil || !strings.Contains(out.String(), "mon-reseau") || !strings.Contains(out.String(), "personnel") {
		t.Errorf("%v : %s", err, out.String())
	}
	if err := profiles([]string{"-donnees", d, "effacer"}, nil, io.Discard); err == nil {
		t.Error("commande inconnue acceptée")
	}
}
