package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/floopich/mire/internal/operator"
)

// profiles liste, exporte ou importe les profils d'operateur. Elle ne lit que
// le dossier des donnees, ni la base ni les autres reglages : elle sert aussi
// quand MIRE_PROFIL designe un profil qui n'est pas encore importe.
func profiles(args []string, in io.Reader, out io.Writer) error {
	data := os.Getenv("MIRE_DONNEES")
	if data == "" {
		data = "."
	}
	fs := flag.NewFlagSet("mire profils", flag.ContinueOnError)
	fs.StringVar(&data, "donnees", data, "dossier des données (MIRE_DONNEES)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	operator.UseDir(filepath.Join(data, operator.DirName))
	rest := fs.Args()
	switch {
	case len(rest) == 0:
		return listProfiles(out)
	case rest[0] == "exporter" && len(rest) == 2:
		return operator.Export(out, rest[1])
	case rest[0] == "importer" && len(rest) == 1:
		p, err := operator.Import(in)
		if errors.Is(err, os.ErrPermission) {
			if e := checkWritable(filepath.Join(data, operator.DirName)); e != nil {
				return e
			}
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Profil importé : %s (%s).\nChoisissez-le dans Réglages, Opérateur et seuils, ou avec MIRE_PROFIL=%s. Déjà choisi : redémarrez Mire.\n", p.ID, p.Name, p.ID)
		return nil
	}
	return errors.New("attendu : mire profils, mire profils exporter ID, ou mire profils importer < fichier.json")
}

func listProfiles(out io.Writer) error {
	all, err := operator.All()
	if err != nil {
		return err
	}
	custom, broken := operator.Custom()
	own := map[string]bool{}
	for _, p := range custom {
		own[p.ID] = true
	}
	fmt.Fprintln(out, "Profils d'opérateur (MIRE_PROFIL) :")
	for _, p := range all {
		note := ""
		if own[p.ID] {
			note += ", personnel"
		}
		if !p.Calibrated {
			note += ", sans seuils"
		}
		fmt.Fprintf(out, "  %-12s %s%s\n", p.ID, p.Name, note)
	}
	for _, b := range broken {
		fmt.Fprintf(out, "  refusé : %s : %v\n", b.File, b.Err)
	}
	return nil
}
