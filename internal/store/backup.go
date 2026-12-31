package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Backup ecrit une copie coherente de la base dans path, pendant que Mire
// tourne : VACUUM INTO lit une image figee de la base et l'ecrit compactee.
// Le fichier ne doit pas exister : il est cree ici, lisible par le seul compte
// du service, avant que SQLite n'y ecrive des secrets.
func Backup(ctx context.Context, db *sql.DB, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// tempFiles sont les copies provisoires du dossier des donnees : une
// sauvegarde envoyee, une restauration recue.
var tempFiles = []string{".sauvegarde-*.db*", ".restauration-*.db*"}

// CleanTemp retire les copies provisoires laissees par un arret brutal : elles
// contiennent les secrets de la base. Une copie recente est peut-etre en
// cours, par une autre commande : elle est gardee. Renvoie le nombre de
// fichiers retires.
func CleanTemp(dir string, now time.Time) int {
	n := 0
	for _, pattern := range tempFiles {
		left, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, p := range left {
			info, err := os.Lstat(p)
			if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < tempAge {
				continue
			}
			if os.Remove(p) == nil {
				n++
			}
		}
	}
	return n
}

// tempAge est l'age a partir duquel une copie provisoire est abandonnee.
const tempAge = time.Hour

// BackupWithout ecrit une copie comme Backup, sans les reglages nommes ni
// les sessions. secure_delete et VACUUM effacent aussi les valeurs retirees
// des pages libres du fichier.
func BackupWithout(ctx context.Context, db *sql.DB, path string, keys []string) error {
	if err := Backup(ctx, db, path); err != nil {
		return err
	}
	c, err := sql.Open(driverName, path)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	c.SetMaxOpenConns(1)
	if _, err := c.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := c.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, k); err != nil {
			return err
		}
	}
	_, err = c.ExecContext(ctx, `VACUUM`)
	return err
}

// Validate verifie qu'un fichier est une base de Mire intacte, sans la
// modifier : une base SQLite d'un autre programme, ou abimee, est refusee.
// Les migrations d'une base plus ancienne s'appliqueront a son ouverture.
func Validate(ctx context.Context, path string) error {
	db, err := sql.Open(driverName, dsn(path))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return errors.New("ce n'est pas une base SQLite")
	}
	var readings int
	if version < 1 || db.QueryRowContext(ctx, `SELECT count(*) FROM readings`).Scan(&readings) != nil {
		return errors.New("ce n'est pas une base de Mire")
	}
	// Une base d'une version plus recente empecherait Mire de demarrer.
	if latest, err := CodeVersion(); err == nil && version > latest {
		return fmt.Errorf("sauvegarde faite par une version plus récente de Mire (schéma %d, celle-ci connaît le %d) : mettez Mire à jour avant de restaurer", version, latest)
	}
	var check string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		return errors.New("la base est abîmée")
	}
	return nil
}
