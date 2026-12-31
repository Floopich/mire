package main

import (
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/floopich/mire/internal/operator"
	"github.com/floopich/mire/internal/settings"
)

// config porte ce qu'il faut savoir avant d'ouvrir la base : ou sont les
// donnees, ou ecouter, quoi journaliser. Tout le reste est un reglage
// (internal/settings), modifiable depuis l'interface.
type config struct {
	DataDir string
	Listen  string
	// Demo fait tourner Mire sur une ligne fictive, dans une base jetable.
	Demo bool
	// TrustedProxies sont les proxys inverses dont X-Forwarded-For est cru.
	TrustedProxies []netip.Prefix
	// Forced regroupe les reglages imposes par l'environnement ou par les
	// options : ils l'emportent sur la page Reglages et y sont verrouilles.
	Forced settings.Source
	// SecretKey chiffre les secrets enregistres ; nil les laisse en clair.
	SecretKey *settings.Key
}

// flagSettings relie les options historiques de la ligne de commande aux
// reglages qu'elles imposent.
var flagSettings = []struct {
	name, key, usage string
}{
	{"profil", settings.Profile, "profil d'opérateur (MIRE_PROFIL)"},
	{"modem", settings.ModemURL, "adresse du modem (MIRE_MODEM)"},
	{"modele", settings.ModemModel, "modèle du modem ; liste : mire modeles (MIRE_MODELE)"},
	{"utilisateur", settings.ModemUser, "identifiant du modem (MIRE_UTILISATEUR)"},
	{"intervalle", settings.Interval, "délai entre deux relevés, par exemple 10m (MIRE_INTERVALLE)"},
	{"retention", settings.RetentionDays, "conservation en jours, 0 pour illimitée (MIRE_RETENTION)"},
	{"taille-max", settings.RetentionGB, "plafond de la base en Go, 0 pour illimité (MIRE_TAILLE_MAX)"},
	{"journal", settings.LogLevel, "niveau du journal : erreurs, normal ou detaille (MIRE_JOURNAL)"},
}

// readSecretFile lit un fichier de secret ; remplacable dans les tests.
var readSecretFile = os.ReadFile

// parseConfig lit l'environnement puis les options, sans argument libre.
func parseConfig(name string, args []string, getenv func(string) string, out io.Writer) (config, error) {
	c, rest, err := parseConfigArgs(name, args, getenv, out)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("argument inattendu : %q", rest[0])
	}
	return c, err
}

// parseConfigArgs lit l'environnement puis les options, et rend les
// arguments qui suivent les options.
func parseConfigArgs(name string, args []string, getenv func(string) string, out io.Writer) (config, []string, error) {
	env := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}
	c := config{Forced: settings.FromEnv(getenv)}
	files, err := settings.SecretFiles(getenv, readSecretFile)
	if err != nil {
		return c, nil, err
	}
	for k, v := range files {
		c.Forced[k] = v
	}
	if c.SecretKey, err = settings.KeyFrom(getenv, readSecretFile); err != nil {
		return c, nil, err
	}

	demoMode, err := strconv.ParseBool(env("MIRE_DEMO", "false"))
	if err != nil {
		return c, nil, fmt.Errorf("MIRE_DEMO : valeur attendue true ou false")
	}

	proxies, err := parseProxies(env("MIRE_PROXY_DE_CONFIANCE", ""))
	if err != nil {
		return c, nil, fmt.Errorf("MIRE_PROXY_DE_CONFIANCE : %w", err)
	}
	c.TrustedProxies = proxies

	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&c.DataDir, "donnees", env("MIRE_DONNEES", "."), "dossier des données (MIRE_DONNEES)")
	fs.StringVar(&c.Listen, "ecoute", env("MIRE_ECOUTE", "0.0.0.0:1340"), "adresse d'écoute de l'interface (MIRE_ECOUTE)")
	fs.BoolVar(&c.Demo, "demo", demoMode, "démonstration sur une ligne fictive, sans modem ni données conservées (MIRE_DEMO)")
	overrides := map[string]*string{}
	for _, f := range flagSettings {
		overrides[f.key] = fs.String(f.name, "", f.usage)
	}
	if err := fs.Parse(args); err != nil {
		return c, nil, err
	}
	for key, v := range overrides {
		if s := strings.TrimSpace(*v); s != "" {
			c.Forced[key] = s
		}
	}
	// Avant de verifier les reglages : un profil personnel est un choix valable.
	operator.UseDir(filepath.Join(c.DataDir, operator.DirName))
	if id := c.Forced[settings.Profile]; id != "" {
		if _, err := operator.Load(id); err != nil {
			return c, nil, err
		}
	}
	return c, fs.Args(), c.Forced.Validate()
}

// parseProxies lit les proxys de confiance : adresses ou plages, separees
// par des virgules ou des espaces (« 172.18.0.0/16, 192.168.1.5 »).
func parseProxies(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		ip, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("%q : adresse ou plage attendue, par exemple 172.18.0.0/16", f)
		}
		ip = ip.Unmap()
		out = append(out, netip.PrefixFrom(ip, ip.BitLen()))
	}
	return out, nil
}
