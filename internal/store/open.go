package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// Open ouvre la base locale et la met au schema attendu. Les pragmas (WAL,
// foreign_keys) sont poses par la chaine de connexion, pour chaque
// connexion du pool.
func Open(path string) (*sql.DB, error) {
	db, err := sql.Open(driverName, dsn(path))
	if err != nil {
		return nil, fmt.Errorf("ouverture de %s: %w", path, err)
	}
	// Un seul ecrivain a la fois de toute facon dans SQLite : quelques
	// connexions suffisent aux lectures concurrentes de l'interface.
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ouverture de %s: %w", path, err)
	}
	if err := backupBeforeMigration(db, path); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := Migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// backupBeforeMigration copie une base existante avant qu'une nouvelle
// version de Mire en change le schema : path.avant-vN, N etant la version du
// schema copie. Une copie deja presente pour cette version est gardee si elle
// est intacte ; les plus anciennes sont retirees. Sans place pour la copie,
// rien n'est migre.
//
// La copie s'ecrit sous un nom provisoire et ne prend le sien qu'une fois
// complete et sur le disque : un arret en cours de route ne laisse jamais une
// copie tronquee prise pour bonne.
func backupBeforeMigration(db *sql.DB, path string) error {
	current, err := schemaVersion(db)
	if err != nil {
		return err
	}
	latest, err := CodeVersion()
	if err != nil {
		return err
	}
	if current == 0 || current >= latest {
		return nil
	}
	target := fmt.Sprintf("%s.avant-v%d", path, current)
	if !intactCopy(target, current) {
		if err := writeCopy(db, target, path+".copie-en-cours"); err != nil {
			return fmt.Errorf("copie de la base avant mise à jour impossible (%w) : libérez de la place, puis relancez Mire", err)
		}
	}
	old, _ := filepath.Glob(path + ".avant-v*")
	for _, f := range old {
		if f != target {
			_ = os.Remove(f)
		}
	}
	return nil
}

// intactCopy dit si une copie existe, est lisible et porte le schema attendu.
func intactCopy(path string, version int) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	db, err := sql.Open(driverName, path)
	if err != nil {
		return false
	}
	defer func() { _ = db.Close() }()
	if v, err := schemaVersion(db); err != nil || v != version {
		return false
	}
	var check string
	return db.QueryRow("PRAGMA integrity_check").Scan(&check) == nil && check == "ok"
}

// writeCopy ecrit la copie sous un nom provisoire, puis la renomme. SQLite ne
// force pas l'ecriture sur le disque apres VACUUM INTO : c'est fait ici.
func writeCopy(db *sql.DB, target, partial string) error {
	if err := os.Remove(partial); err != nil && !os.IsNotExist(err) {
		return err
	}
	defer func() { _ = os.Remove(partial) }()
	if err := Backup(context.Background(), db, partial); err != nil {
		return err
	}
	// Elle contient le mot de passe du modem, comme la base.
	if err := os.Chmod(partial, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(partial, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(partial, target)
}
