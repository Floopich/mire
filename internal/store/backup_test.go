package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSauvegardeCoherente(t *testing.T) {
	db := baseTest(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_000, 0).UTC()
	for i := range 3 {
		if _, err := SaveSnapshot(ctx, db, exemple(at.Add(time.Duration(i)*time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(t.TempDir(), "copie.db")
	if err := Backup(ctx, db, target); err != nil {
		t.Fatal(err)
	}
	copie, err := Open(target)
	if err != nil {
		t.Fatalf("la sauvegarde ne s'ouvre pas : %v", err)
	}
	defer func() { _ = copie.Close() }()
	var n int
	if err := copie.QueryRow("SELECT count(*) FROM readings").Scan(&n); err != nil || n != 3 {
		t.Errorf("%d releves dans la copie (%v), attendu 3", n, err)
	}
	if err := Backup(ctx, db, target); err == nil {
		t.Error("une sauvegarde ne doit pas ecraser un fichier existant")
	}
}

func TestNotes(t *testing.T) {
	db := baseTest(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_000, 0).UTC()
	if err := AddNote(ctx, db, at, "Technicien passé"); err != nil {
		t.Fatal(err)
	}
	if err := SaveEvents(ctx, db, []Event{{Time: at, Kind: "etat", Message: "releve"}}); err != nil {
		t.Fatal(err)
	}
	list, err := Events(ctx, db, EventFilter{From: at.Add(-time.Hour), To: at.Add(time.Hour)})
	if err != nil || len(list) != 2 {
		t.Fatalf("%d evenements (%v)", len(list), err)
	}
	for _, e := range list {
		ok, err := DeleteNote(ctx, db, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if ok != (e.Kind == NoteKind) {
			t.Errorf("%s supprime : %v", e.Kind, ok)
		}
	}
}

func TestSauvegardeSansSecrets(t *testing.T) {
	db := baseTest(t)
	ctx := context.Background()
	if _, err := SaveSnapshot(ctx, db, exemple(time.Unix(1_700_000_000, 0).UTC())); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"secret.a": "temoin-secret-81f3", "garde": "valeur-gardee"} {
		if err := SetSetting(ctx, db, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO sessions (token_hash, created_at, expires_at) VALUES ('temoin-session-5c2e', 1, 9999999999)`); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "copie.db")
	if err := BackupWithout(ctx, db, target, []string{"secret.a"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, temoin := range []string{"temoin-secret-81f3", "temoin-session-5c2e"} {
		if bytes.Contains(raw, []byte(temoin)) {
			t.Errorf("%s reste dans le fichier", temoin)
		}
	}
	if !bytes.Contains(raw, []byte("valeur-gardee")) {
		t.Error("les autres reglages doivent rester")
	}
	if err := Validate(ctx, target); err != nil {
		t.Errorf("copie invalide : %v", err)
	}
}

// Un secret change ou efface ne reste pas dans les pages libres de la base.
func TestLaBaseEffaceVraimentCeQuiEstSupprime(t *testing.T) {
	db := baseTest(t)
	var on int
	if err := db.QueryRow(`PRAGMA secure_delete`).Scan(&on); err != nil || on != 1 {
		t.Errorf("secure_delete = %d (%v), attendu 1", on, err)
	}
}

func TestUneSauvegardeNEstLisibleQueParLeService(t *testing.T) {
	db := baseTest(t)
	target := filepath.Join(t.TempDir(), "copie.db")
	if err := Backup(context.Background(), db, target); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o600 || info.Size() == 0 {
		t.Errorf("copie %v %v", info, err)
	}
	// Une copie qui echoue ne laisse rien.
	_ = db.Close()
	rate := filepath.Join(t.TempDir(), "rate.db")
	if err := Backup(context.Background(), db, rate); err == nil {
		t.Error("base fermee : une erreur est attendue")
	}
	if _, err := os.Stat(rate); !os.IsNotExist(err) {
		t.Error("une copie manquee reste sur le disque")
	}
}

func TestLesCopiesAbandonneesSontRetirees(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for nom, age := range map[string]time.Duration{
		".sauvegarde-aa.db": 2 * time.Hour, ".sauvegarde-aa.db-journal": 2 * time.Hour, ".restauration-bb.db": 48 * time.Hour,
		".sauvegarde-cc.db": time.Minute, "mire.db": 48 * time.Hour, "mire.db.avant-v11": 48 * time.Hour,
		"sauvegarde-a-moi.db": 48 * time.Hour, "mire.db.avant-restauration-20260101-000000": 48 * time.Hour,
	} {
		p := filepath.Join(dir, nom)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if n := CleanTemp(dir, now); n != 3 {
		t.Errorf("%d fichiers retires, attendu 3", n)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 5 {
		t.Errorf("reste %v", left)
	}
}
