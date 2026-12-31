// Package operator porte les profils d'operateur : adresse et modele du
// modem par defaut, seuils de la ligne. Un operateur est un fichier JSON
// dans profiles/, ou un profil personnel (custom.go).
package operator

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

//go:embed profiles/*.json
var profileFS embed.FS

// Range est un intervalle ferme, en dBmV.
type Range struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// Contains indique si une valeur tombe dans l'intervalle.
func (r Range) Contains(v float64) bool { return v >= r.Min && v <= r.Max }

// PowerBands qualifie une puissance par intervalles emboites.
type PowerBands struct {
	Good     Range `json:"good"`
	Warning  Range `json:"warning"`
	Critical Range `json:"critical"`
}

// SNRBands qualifie un rapport signal/bruit par planchers.
//
// Contrairement a la puissance, seul le bas compte : un SNR trop eleve n'est
// pas un defaut.
type SNRBands struct {
	GoodMin     float64 `json:"good_min"`
	WarningMin  float64 `json:"warning_min"`
	CriticalMin float64 `json:"critical_min"`
}

// ModulationLimits borne la modulation acceptable en voie montante.
type ModulationLimits struct {
	CriticalMaxQAM  int `json:"critical_max_qam"`
	WarningMaxQAM   int `json:"warning_max_qam"`
	ToleratedMaxQAM int `json:"tolerated_max_qam,omitempty"`
	// Usual est la modulation habituelle declaree par l'abonne ; elle ne
	// vient jamais d'un profil.
	Usual int `json:"-"`
}

// ErrorLimits borne les erreurs de la voie descendante, jugees sur une
// fenetre glissante et au-dela d'un volume minimal.
type ErrorLimits struct {
	UncorrectablePctWarning  float64 `json:"uncorrectable_pct_warning"`
	UncorrectablePctCritical float64 `json:"uncorrectable_pct_critical"`
	// WindowHours est la fenetre de jugement ; 24 h par defaut, pour couvrir
	// les heures de pointe du soir.
	WindowHours int `json:"window_hours"`
	// MinCodewords est le nombre d'erreurs, corrigees ou non, en dessous
	// duquel la proportion n'est pas jugee ; 1 000 par defaut.
	MinCodewords int64 `json:"min_codewords"`
	// SpikeUncorrectable est le nombre d'erreurs non corrigees, sur toute la
	// ligne et entre deux releves, qui fait inscrire un pic au journal ;
	// 1 000 par defaut.
	SpikeUncorrectable int64 `json:"spike_uncorrectable"`
}

// Window renvoie la fenetre de jugement des erreurs.
func (e ErrorLimits) Window() time.Duration {
	if e.WindowHours <= 0 {
		return 24 * time.Hour
	}
	return time.Duration(e.WindowHours) * time.Hour
}

// MinVolume renvoie le volume minimal pour juger une proportion.
func (e ErrorLimits) MinVolume() int64 {
	if e.MinCodewords <= 0 {
		return 1000
	}
	return e.MinCodewords
}

// Spike renvoie le seuil d'un pic d'erreurs non corrigees.
func (e ErrorLimits) Spike() int64 {
	if e.SpikeUncorrectable <= 0 {
		return 1000
	}
	return e.SpikeUncorrectable
}

// Thresholds est le jeu de seuils complet d'un profil.
//
// Les cartes sont indexees par modulation ("256QAM", "ofdm", "sc_qam"...).
// DefaultKey donne la modulation a utiliser quand le modem en annonce une
// inconnue.
type Thresholds struct {
	DownstreamPower    map[string]PowerBands `json:"downstream_power"`
	DownstreamDefault  string                `json:"downstream_default"`
	UpstreamPower      map[string]PowerBands `json:"upstream_power"`
	UpstreamDefault    string                `json:"upstream_default"`
	SNR                map[string]SNRBands   `json:"snr"`
	SNRDefault         string                `json:"snr_default"`
	UpstreamModulation ModulationLimits      `json:"upstream_modulation"`
	UpstreamOFDMA      ModulationLimits      `json:"upstream_ofdma"`
	Errors             ErrorLimits           `json:"errors"`
}

// Profile decrit un operateur et la facon d'analyser ses lignes.
type Profile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Region string `json:"region"`
	// Country est le code ISO du pays de l'operateur : il decide des regles
	// legales qui s'appliquent, comme la compensation belge.
	Country string `json:"country,omitempty"`
	// TimeZone est le fuseau des heures affichees quand TZ n'est pas defini.
	TimeZone        string `json:"time_zone,omitempty"`
	DefaultModemURL string `json:"default_modem_url"`
	// DefaultModem est l'identifiant du pilote a utiliser quand l'abonne n'en
	// choisit pas : le modem fourni par l'operateur.
	DefaultModem string `json:"default_modem,omitempty"`
	Calibrated   bool   `json:"calibrated"`
	// Validated dit que les seuils ont ete confrontes a des releves de ce
	// reseau ; sinon, ils ne sont que des references a confirmer.
	Validated bool `json:"validated,omitempty"`
	// Basis dit en une phrase d'ou viennent les seuils.
	Basis      string     `json:"basis,omitempty"`
	Source     string     `json:"source,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Thresholds Thresholds `json:"thresholds"`
}

// DownstreamPowerFor renvoie les bandes de puissance descendante applicables.
func (t Thresholds) DownstreamPowerFor(modulation string) (PowerBands, bool) {
	b, _, ok := lookup(t.DownstreamPower, modulation, t.DownstreamDefault)
	return b, ok
}

// UpstreamPowerFor renvoie les bandes de puissance montante applicables.
func (t Thresholds) UpstreamPowerFor(modulation string) (PowerBands, bool) {
	b, _, ok := lookup(t.UpstreamPower, modulation, t.UpstreamDefault)
	return b, ok
}

// SNRFor renvoie les planchers de SNR applicables.
func (t Thresholds) SNRFor(modulation string) (SNRBands, bool) {
	b, _, ok := lookup(t.SNR, modulation, t.SNRDefault)
	return b, ok
}

// DownstreamPowerKey, UpstreamPowerKey et SNRKey disent quelle ligne du
// tableau s'applique : la modulation du canal, ou celle par defaut quand le
// profil ne la connait pas.
func (t Thresholds) DownstreamPowerKey(modulation string) string {
	_, k, _ := lookup(t.DownstreamPower, modulation, t.DownstreamDefault)
	return k
}

func (t Thresholds) UpstreamPowerKey(modulation string) string {
	_, k, _ := lookup(t.UpstreamPower, modulation, t.UpstreamDefault)
	return k
}

func (t Thresholds) SNRKey(modulation string) string {
	_, k, _ := lookup(t.SNR, modulation, t.SNRDefault)
	return k
}

func lookup[T any](table map[string]T, key, fallback string) (T, string, bool) {
	var zero T
	if len(table) == 0 {
		return zero, "", false
	}
	if v, ok := table[normalize(key)]; ok {
		return v, normalize(key), true
	}
	if v, ok := table[fallback]; ok {
		return v, fallback, true
	}
	return zero, "", false
}

// normalize ramene les ecritures de modulation ("256QAM", "256 QAM",
// "qam256") a une cle unique.
func normalize(modulation string) string {
	s := strings.ToLower(strings.TrimSpace(modulation))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	if strings.HasPrefix(s, "qam") && len(s) > 3 {
		s = s[3:] + "qam"
	}
	if strings.HasSuffix(s, "qam") {
		return strings.ToUpper(strings.TrimSuffix(s, "qam")) + "QAM"
	}
	return s
}

// Load lit un profil : embarque, sinon personnel.
func Load(id string) (Profile, error) {
	if !builtin(id) {
		return loadCustom(id)
	}
	data, err := profileFS.ReadFile("profiles/" + id + ".json")
	if err != nil {
		return Profile{}, fmt.Errorf("profil %q inconnu", id)
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return Profile{}, fmt.Errorf("profil %q illisible: %w", id, err)
	}
	if p.ID != id {
		return Profile{}, fmt.Errorf("le profil %q déclare l'identifiant %q", id, p.ID)
	}
	return p, nil
}

// All renvoie tous les profils, personnels compris, tries par identifiant.
func All() ([]Profile, error) {
	entries, err := profileFS.ReadDir("profiles")
	if err != nil {
		return nil, err
	}
	var out []Profile
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".json")
		p, err := Load(id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	custom, _ := Custom()
	out = append(out, custom...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
