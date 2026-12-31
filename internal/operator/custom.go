package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Un abonne d'un autre reseau ecrit ses propres seuils sans recompiler Mire :
// un fichier <id>.json dans le dossier profils des donnees, au format des
// profils embarques. Il est verifie a la lecture : un seuil mal ecrit
// donnerait un jugement faux.

// DirName est le sous-dossier des donnees ou se placent ces profils.
const DirName = "profils"

// maxCustomSize borne un fichier de profil : un vrai tient en quelques Ko.
const maxCustomSize = 256 << 10

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

var (
	customMu  sync.RWMutex
	customDir string
)

// UseDir designe le dossier des profils personnels ; vide, il n'y en a pas.
func UseDir(dir string) {
	customMu.Lock()
	defer customMu.Unlock()
	customDir = dir
}

func dir() string {
	customMu.RLock()
	defer customMu.RUnlock()
	return customDir
}

func builtin(id string) bool {
	if !idPattern.MatchString(id) {
		return false
	}
	_, err := profileFS.ReadFile("profiles/" + id + ".json")
	return err == nil
}

func loadCustom(id string) (Profile, error) {
	d := dir()
	if d == "" || !idPattern.MatchString(id) {
		return Profile{}, fmt.Errorf("profil %q inconnu", id)
	}
	f, err := os.Open(filepath.Join(d, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Profile{}, fmt.Errorf("profil %q inconnu", id)
	}
	if err != nil {
		return Profile{}, fmt.Errorf("profil %q : %w", id, err)
	}
	defer func() { _ = f.Close() }()
	p, err := Parse(f)
	if err != nil {
		return Profile{}, fmt.Errorf("profil %q : %w", id, err)
	}
	if p.ID != id {
		return Profile{}, fmt.Errorf("profil %q : le fichier déclare l'identifiant %q", id, p.ID)
	}
	return p, nil
}

// Broken est un fichier du dossier des profils que Mire ne peut pas employer.
type Broken struct {
	File string
	Err  error
}

// Custom renvoie les profils personnels, et les fichiers refuses.
func Custom() ([]Profile, []Broken) {
	d := dir()
	if d == "" {
		return nil, nil
	}
	files, _ := filepath.Glob(filepath.Join(d, "*.json"))
	sort.Strings(files)
	var out []Profile
	var broken []Broken
	for _, f := range files {
		name := filepath.Base(f)
		id := strings.TrimSuffix(name, ".json")
		if !idPattern.MatchString(id) {
			broken = append(broken, Broken{name, errors.New("nom de fichier attendu en minuscules, chiffres et tirets")})
			continue
		}
		p, err := loadCustom(id)
		if err != nil {
			broken = append(broken, Broken{name, err})
			continue
		}
		out = append(out, p)
	}
	return out, broken
}

// Import verifie un profil et l'ecrit dans le dossier des profils
// personnels, a la place de sa version precedente.
func Import(r io.Reader) (Profile, error) {
	d := dir()
	if d == "" {
		return Profile{}, errors.New("aucun dossier de profils")
	}
	data, err := io.ReadAll(io.LimitReader(r, maxCustomSize+1))
	if err != nil {
		return Profile{}, err
	}
	p, err := Parse(bytes.NewReader(data))
	if err != nil {
		return Profile{}, err
	}
	if err := os.MkdirAll(d, 0o750); err != nil {
		return Profile{}, err
	}
	// Ecrit a cote puis renomme : Mire, en marche, ne lit jamais un fichier a
	// moitie ecrit.
	tmp, err := os.CreateTemp(d, ".import-*")
	if err != nil {
		return Profile{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return Profile{}, err
	}
	return p, os.Rename(tmp.Name(), filepath.Join(d, p.ID+".json"))
}

// Parse lit et verifie un profil personnel.
func Parse(r io.Reader) (Profile, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxCustomSize+1))
	if err != nil {
		return Profile{}, err
	}
	if len(data) > maxCustomSize {
		return Profile{}, errors.New("fichier trop volumineux")
	}
	// Le Bloc-notes de Windows ajoute une marque en tete.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	dec := json.NewDecoder(bytes.NewReader(data))
	// Un champ mal orthographie serait ignore, et son seuil avec lui.
	dec.DisallowUnknownFields()
	var p Profile
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("fichier illisible : %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Profile{}, errors.New("fichier illisible : texte après la fin du profil")
	}
	if err := p.check(); err != nil {
		return Profile{}, err
	}
	return p, nil
}

func (p *Profile) check() error {
	if !idPattern.MatchString(p.ID) {
		return errors.New("id : minuscules, chiffres et tirets, 40 caractères au plus")
	}
	if builtin(p.ID) {
		return fmt.Errorf("id : %q est un profil fourni avec Mire, choisissez un autre identifiant", p.ID)
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("name : nom de l'opérateur attendu")
	}
	if p.DefaultModemURL == "" {
		p.DefaultModemURL = "http://192.168.100.1"
	}
	if !strings.HasPrefix(p.DefaultModemURL, "http://") && !strings.HasPrefix(p.DefaultModemURL, "https://") {
		return errors.New("default_modem_url : adresse attendue sous la forme http://192.168.100.1")
	}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil {
			return fmt.Errorf("time_zone : fuseau %q inconnu, par exemple Europe/Paris", p.TimeZone)
		}
	}
	if !p.Calibrated {
		// Sans jugement demande, des seuils seraient montres sans servir.
		p.Thresholds = Thresholds{}
		return nil
	}
	return p.Thresholds.check()
}

func (t *Thresholds) check() error {
	var err error
	if t.DownstreamPower, t.DownstreamDefault, err = checkTable("downstream_power", "downstream_default", t.DownstreamPower, t.DownstreamDefault, checkPower); err != nil {
		return err
	}
	if t.UpstreamPower, t.UpstreamDefault, err = checkTable("upstream_power", "upstream_default", t.UpstreamPower, t.UpstreamDefault, checkPower); err != nil {
		return err
	}
	if t.SNR, t.SNRDefault, err = checkTable("snr", "snr_default", t.SNR, t.SNRDefault, checkSNR); err != nil {
		return err
	}
	for _, m := range []struct {
		name string
		ModulationLimits
	}{{"upstream_modulation", t.UpstreamModulation}, {"upstream_ofdma", t.UpstreamOFDMA}} {
		if m.CriticalMaxQAM < 0 || m.WarningMaxQAM < m.CriticalMaxQAM ||
			(m.ToleratedMaxQAM != 0 && m.ToleratedMaxQAM < m.WarningMaxQAM) {
			return fmt.Errorf("%s : attendu critical_max_qam ≤ warning_max_qam ≤ tolerated_max_qam", m.name)
		}
	}
	e := t.Errors
	if e.UncorrectablePctWarning <= 0 || e.UncorrectablePctCritical < e.UncorrectablePctWarning || e.UncorrectablePctCritical > 100 {
		return errors.New("errors : attendu 0 < uncorrectable_pct_warning ≤ uncorrectable_pct_critical ≤ 100")
	}
	if e.WindowHours < 0 || e.MinCodewords < 0 || e.SpikeUncorrectable < 0 {
		return errors.New("errors : valeur négative")
	}
	return nil
}

// checkTable ramene les modulations a leur ecriture unique et verifie chaque
// ligne ; la ligne par defaut doit exister, sinon un canal d'une modulation
// absente du tableau ne serait pas juge.
func checkTable[T any](name, defName string, table map[string]T, def string, check func(T) error) (map[string]T, string, error) {
	if len(table) == 0 {
		return nil, "", fmt.Errorf("%s : seuils attendus, ou calibrated à false", name)
	}
	out := make(map[string]T, len(table))
	for k, v := range table {
		key := normalize(k)
		if _, dup := out[key]; dup {
			return nil, "", fmt.Errorf("%s : %s est donné deux fois", name, key)
		}
		if err := check(v); err != nil {
			return nil, "", fmt.Errorf("%s, %s : %w", name, k, err)
		}
		out[key] = v
	}
	def = normalize(def)
	if _, ok := out[def]; !ok {
		return nil, "", fmt.Errorf("%s : une des lignes de %s attendue", defName, name)
	}
	return out, def, nil
}

func checkPower(b PowerBands) error {
	if b.Good.Min >= b.Good.Max || b.Warning.Min > b.Good.Min || b.Warning.Max < b.Good.Max ||
		b.Critical.Min > b.Warning.Min || b.Critical.Max < b.Warning.Max {
		return errors.New("les plages doivent s'emboîter, good dans warning, warning dans critical")
	}
	return nil
}

func checkSNR(b SNRBands) error {
	if b.CriticalMin <= 0 || b.WarningMin < b.CriticalMin || b.GoodMin < b.WarningMin {
		return errors.New("attendu good_min ≥ warning_min ≥ critical_min > 0")
	}
	return nil
}

// Export ecrit un profil au format JSON : le modele d'un profil personnel.
func Export(w io.Writer, id string) error {
	p, err := Load(id)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(p)
}
