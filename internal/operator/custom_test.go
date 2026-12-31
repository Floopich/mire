package operator

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modele rend le profil VOO sous un autre identifiant, modifie par f.
func modele(t *testing.T, f func(m map[string]any)) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := Export(&b, "voo"); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	m["id"], m["name"] = "mon-reseau", "Mon réseau"
	if f != nil {
		f(m)
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func dossier(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), DirName)
	UseDir(d)
	t.Cleanup(func() { UseDir("") })
	return d
}

func TestImporterUnProfilPersonnel(t *testing.T) {
	d := dossier(t)
	data := modele(t, func(m map[string]any) {
		th := m["thresholds"].(map[string]any)
		snr := th["snr"].(map[string]any)
		snr["qam 256"] = snr["256QAM"]
		delete(snr, "256QAM")
		th["snr_default"] = "qam256"
	})
	if _, err := Import(bytes.NewReader(append([]byte("\xef\xbb\xbf"), data...))); err != nil {
		t.Fatal(err)
	}
	p, err := Load("mon-reseau")
	if err != nil || p.Name != "Mon réseau" {
		t.Fatalf("%+v, %v", p.Name, err)
	}
	if b, ok := p.Thresholds.SNRFor("256QAM"); !ok || b.GoodMin != 35 {
		t.Errorf("modulation ecrite autrement : %+v", b)
	}
	all, err := All()
	if err != nil || len(all) != 4 {
		t.Errorf("%d profils, %v", len(all), err)
	}
	if left, _ := filepath.Glob(filepath.Join(d, ".import-*")); len(left) != 0 {
		t.Errorf("fichiers provisoires : %v", left)
	}
}

func TestUnProfilFauxEstRefuse(t *testing.T) {
	th := func(m map[string]any) map[string]any { return m["thresholds"].(map[string]any) }
	cas := map[string]func(m map[string]any){
		"fourni avec Mire":  func(m map[string]any) { m["id"] = "voo" },
		"id :":              func(m map[string]any) { m["id"] = "../voo" },
		"name":              func(m map[string]any) { m["name"] = " " },
		"unknown field":     func(m map[string]any) { m["seuils"] = 1 },
		"time_zone":         func(m map[string]any) { m["time_zone"] = "Europe/Nulle" },
		"default_modem_url": func(m map[string]any) { m["default_modem_url"] = "javascript:alert(1)" },
		"snr_default":       func(m map[string]any) { th(m)["snr_default"] = "8QAM" },
		"upstream_power :":  func(m map[string]any) { delete(th(m), "upstream_power") },
		"errors :":          func(m map[string]any) { delete(th(m), "errors") },
		"s'emboîter": func(m map[string]any) {
			th(m)["downstream_power"].(map[string]any)["64QAM"].(map[string]any)["good"] = map[string]any{"min": -20, "max": 8}
		},
		"good_min": func(m map[string]any) {
			th(m)["snr"].(map[string]any)["64QAM"].(map[string]any)["good_min"] = 10
		},
		"critical_max_qam": func(m map[string]any) {
			th(m)["upstream_ofdma"].(map[string]any)["critical_max_qam"] = 256
		},
	}
	for attendu, f := range cas {
		d := dossier(t)
		_, err := Import(bytes.NewReader(modele(t, f)))
		if err == nil || !strings.Contains(err.Error(), attendu) {
			t.Errorf("%s : %v", attendu, err)
		}
		if files, _ := os.ReadDir(d); len(files) != 0 {
			t.Errorf("%s : fichier écrit malgré le refus", attendu)
		}
	}
}

func TestProfilPersonnelSansSeuils(t *testing.T) {
	p, err := Parse(strings.NewReader(`{"id":"x","name":"X","calibrated":false}`))
	if err != nil || p.Calibrated || p.DefaultModemURL == "" {
		t.Errorf("%+v, %v", p, err)
	}
	if _, err := Parse(strings.NewReader(`{"id":"x","name":"X"} {}`)); err == nil {
		t.Error("texte après la fin accepté")
	}
}

// Un fichier abime ou au nom trompeur n'empeche pas les autres de servir.
func TestUnFichierAbimeNeGenePasLesAutres(t *testing.T) {
	d := dossier(t)
	if _, err := Import(bytes.NewReader(modele(t, nil))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"casse.json": "{", "voo.json": `{"id":"voo","name":"Faux"}`,
		"autre.json": `{"id":"different","name":"X"}`, "Nom Faux.json": "{}"} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ok, broken := Custom()
	if len(ok) != 1 || len(broken) != 4 {
		t.Errorf("%d valables, %d refusés : %v", len(ok), len(broken), broken)
	}
	if p, err := Load("voo"); err != nil || p.Name != "VOO / Orange" {
		t.Errorf("le profil fourni est remplacé : %q, %v", p.Name, err)
	}
	for _, id := range []string{"../../etc/passwd", "casse", "absent", ""} {
		if _, err := Load(id); err == nil {
			t.Errorf("%q accepté", id)
		}
	}
}

// Les profils fournis respectent les regles exigees d'un profil personnel.
func TestLesProfilsFournisPassentLeControle(t *testing.T) {
	for _, id := range []string{"voo", "telenet"} {
		p, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Thresholds.check(); err != nil {
			t.Errorf("%s : %v", id, err)
		}
	}
}
