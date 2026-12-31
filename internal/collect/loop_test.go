package collect

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/floopich/mire/internal/docsis"
	"github.com/floopich/mire/internal/modem"
	"github.com/floopich/mire/internal/store"
)

type sourceFausse struct {
	mu      sync.Mutex
	appels  int
	echecs  int // les N premiers appels echouent
	panneur bool
}

func (s *sourceFausse) Snapshot(context.Context) (docsis.RawSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appels++
	if s.appels <= s.echecs {
		return docsis.RawSnapshot{}, errors.New("modem injoignable")
	}
	if s.panneur {
		return docsis.RawSnapshot{}, errors.New("panne permanente")
	}
	return docsis.RawSnapshot{
		DOCSIS: "3.1",
		Downstream: []docsis.RawDownstream{
			{ChannelID: 1, PowerLevel: "1.5", MSE: "-38.9", Modulation: "256QAM"},
		},
		Upstream: []docsis.RawUpstream{{ChannelID: 5, PowerLevel: "45.5"}},
	}, nil
}

func (s *sourceFausse) nbAppels() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appels
}

func baseTest(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "mire.db"))
	if err != nil {
		t.Fatalf("ouverture: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func muet() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestUnReleveEstPrisImmediatement(t *testing.T) {
	// Attendre l'intervalle complet avant le moindre releve donnerait
	// l'impression d'un demarrage rate.
	src := &sourceFausse{}
	db := baseTest(t)
	c := New(src, db, Options{Interval: time.Hour, Logger: muet()})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = c.Run(ctx); close(done) }()

	deadline := time.After(2 * time.Second)
	for src.nbAppels() == 0 {
		select {
		case <-deadline:
			t.Fatal("aucun releve dans les deux secondes suivant le demarrage")
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	cancel()
	<-done

	var n int
	if err := db.QueryRow("SELECT count(*) FROM readings").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d releves enregistres, attendu 1", n)
	}
}

func TestUnEchecNInterromptPasLaBoucle(t *testing.T) {
	// Un modem qui redemarre ne doit pas arreter la collecte : c'est
	// precisement le moment qu'on veut documenter.
	src := &sourceFausse{echecs: 1}
	db := baseTest(t)
	c := New(src, db, Options{Interval: 20 * time.Millisecond, Logger: muet()})

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_ = c.Run(ctx)

	if src.nbAppels() < 2 {
		t.Fatalf("%d appels, la boucle s'est arretee au premier echec", src.nbAppels())
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM readings").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Error("aucun releve enregistre apres reprise")
	}
}

func TestPanneContinueNEcritRien(t *testing.T) {
	src := &sourceFausse{panneur: true}
	db := baseTest(t)
	c := New(src, db, Options{Interval: 20 * time.Millisecond, Logger: muet()})

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_ = c.Run(ctx)

	var n int
	if err := db.QueryRow("SELECT count(*) FROM readings").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d releves ecrits alors que la source echoue toujours", n)
	}
}

func TestAnnulationArreteProprement(t *testing.T) {
	src := &sourceFausse{}
	c := New(src, baseTest(t), Options{Interval: time.Hour, Logger: muet()})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("attendu context.Canceled, obtenu %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("la boucle ne s'est pas arretee apres annulation")
	}
}

func TestValeursParDefaut(t *testing.T) {
	c := New(&sourceFausse{}, baseTest(t), Options{})
	if c.opts.Interval != 10*time.Minute {
		t.Errorf("intervalle par defaut %v, attendu 10m", c.opts.Interval)
	}
	// Zero partout veut dire illimite, comme le dit la page Reglages : la
	// boucle ne substitue pas une conservation de son choix.
	if c.opts.Retention != (store.Retention{}) {
		t.Errorf("retention %+v, attendu illimitée", c.opts.Retention)
	}
}

func TestLaPurgePasseDesLeDepart(t *testing.T) {
	// Relancee plus d'une fois par jour, l'instance doit purger quand meme.
	db := baseTest(t)
	ctx := context.Background()
	old := docsis.RawSnapshot{Downstream: []docsis.RawDownstream{{ChannelID: 1, Frequency: "442 MHz", PowerLevel: "1"}}}
	if _, err := store.SaveSnapshot(ctx, db, old.Normalize(time.Now().AddDate(0, 0, -40))); err != nil {
		t.Fatal(err)
	}
	c := New(&sourceFausse{}, db, Options{Logger: muet(), Interval: time.Hour, Retention: store.Retention{Days: 30}})
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- c.Run(run) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		first, err := store.FirstReadingTime(ctx, db)
		if err == nil && time.Since(first) < 24*time.Hour {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("relevé de 40 jours toujours présent : %v %v", first, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestLaPurgeTourneSansCollecte(t *testing.T) {
	db := baseTest(t)
	ctx := context.Background()
	old := docsis.RawSnapshot{Downstream: []docsis.RawDownstream{{ChannelID: 1, Frequency: "442 MHz", PowerLevel: "1"}}}
	if _, err := store.SaveSnapshot(ctx, db, old.Normalize(time.Now().AddDate(0, 0, -40))); err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- PurgeLoop(run, db, store.Retention{Days: 30}, time.Hour, muet()) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if n, err := store.ReadingCount(ctx, db); err == nil && n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("la purge sans collecte n'a pas tourné")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestCollectOnceRemonteLErreur(t *testing.T) {
	// A la difference de la boucle, le releve unique sert au diagnostic :
	// l'erreur doit revenir a l'appelant, pas seulement dans les logs.
	c := New(&sourceFausse{panneur: true}, baseTest(t), Options{Logger: muet()})
	if _, err := c.CollectOnce(context.Background()); err == nil {
		t.Error("un echec de releve unique doit remonter")
	}
}

type observateur struct {
	releves, echecs int
}

func (o *observateur) Recorded(context.Context, docsis.Snapshot) { o.releves++ }
func (o *observateur) Failed(context.Context, error)             { o.echecs++ }

func TestLObservateurSuitChaqueReleve(t *testing.T) {
	src := &sourceFausse{echecs: 2}
	obs := &observateur{}
	c := New(src, baseTest(t), Options{Logger: muet(), Observer: obs})
	ctx := context.Background()
	c.collect(ctx) // releve manque
	c.collect(ctx) // second essai manque : un seul echec
	c.collect(ctx) // releve
	if obs.echecs != 1 || obs.releves != 1 {
		t.Errorf("observateur : %d echecs, %d releves, attendu 1 et 1", obs.echecs, obs.releves)
	}
}

func TestLeRythmeSuitPace(t *testing.T) {
	// Intervalle d'une heure, mais Pace demande 10 ms : la boucle doit
	// suivre Pace, recalcule apres chaque releve.
	src := &sourceFausse{}
	db := baseTest(t)
	c := New(src, db, Options{Interval: time.Hour, Logger: muet(),
		Pace: func(context.Context) time.Duration { return 10 * time.Millisecond }})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_ = c.Run(ctx)
	if src.nbAppels() < 5 {
		t.Errorf("%d appels : le rythme de Pace n'est pas suivi", src.nbAppels())
	}
}

func TestUnReveilRecalculeLAttente(t *testing.T) {
	// Une heure d'attente en cours ; le reveil la remplace par le rythme
	// rapproche, sans attendre l'heure.
	src := &sourceFausse{}
	db := baseTest(t)
	var mu sync.Mutex
	pace := time.Hour
	wake := make(chan struct{}, 1)
	c := New(src, db, Options{Interval: time.Hour, Logger: muet(), Wake: wake,
		Pace: func(context.Context) time.Duration { mu.Lock(); defer mu.Unlock(); return pace }})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { _ = c.Run(ctx) }()
	for src.nbAppels() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	pace = 10 * time.Millisecond
	mu.Unlock()
	wake <- struct{}{}
	deadline := time.Now().Add(time.Second)
	for src.nbAppels() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("le réveil n'a pas rapproché le relevé suivant")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestUnReleveManqueADroitAUnSecondEssai(t *testing.T) {
	// Le modem laisse une lecture sans reponse, puis repond : aucun echec
	// n'est signale, et le rythme normal reprend.
	src := &sourceFausse{echecs: 1}
	obs := &observateur{}
	c := New(src, baseTest(t), Options{Logger: muet(), Observer: obs})
	ctx := context.Background()
	if d := c.collect(ctx); d != time.Minute {
		t.Errorf("second essai dans %s, attendu une minute", d)
	}
	if d := c.collect(ctx); d != 10*time.Minute {
		t.Errorf("releve suivant dans %s, attendu 10 minutes", d)
	}
	if obs.echecs != 0 || obs.releves != 1 {
		t.Errorf("%d echecs et %d releves, attendu 0 et 1", obs.echecs, obs.releves)
	}

	// Une panne qui dure : un essai de plus par releve, pas davantage.
	src.panneur = true
	want := []time.Duration{time.Minute, 10 * time.Minute, time.Minute, 10 * time.Minute}
	for i, w := range want {
		if d := c.collect(ctx); d != w {
			t.Errorf("essai %d : suivant dans %s, attendu %s", i+1, d, w)
		}
	}
	if obs.echecs != 2 {
		t.Errorf("%d echecs, attendu 2", obs.echecs)
	}
}

// refus joue un modem qui refuse les identifiants.
type refus struct{ appels int }

func (r *refus) Snapshot(context.Context) (docsis.RawSnapshot, error) {
	r.appels++
	return docsis.RawSnapshot{}, modem.ErrAuth
}

func TestPasDeSecondEssaiInutile(t *testing.T) {
	ctx := context.Background()
	obs := &observateur{}
	c := New(&refus{}, baseTest(t), Options{Logger: muet(), Observer: obs})
	if d := c.collect(ctx); d != 10*time.Minute || obs.echecs != 1 {
		t.Errorf("refus d'identifiants : suivant dans %s, %d echecs", d, obs.echecs)
	}
	// Releves deja rapproches : le suivant tient lieu de second essai.
	obs = &observateur{}
	c = New(&sourceFausse{panneur: true}, baseTest(t), Options{Logger: muet(), Observer: obs,
		Pace: func(context.Context) time.Duration { return time.Minute }})
	if d := c.collect(ctx); d != time.Minute || obs.echecs != 1 {
		t.Errorf("releves rapproches : suivant dans %s, %d echecs", d, obs.echecs)
	}
	// Arret demande : ni second essai ni echec.
	obs = &observateur{}
	arret, cancel := context.WithCancel(ctx)
	cancel()
	c = New(&attente{}, baseTest(t), Options{Logger: muet(), Observer: obs})
	c.collect(arret)
	if obs.echecs != 0 || c.retrying {
		t.Errorf("arret : %d echecs, second essai %v", obs.echecs, c.retrying)
	}
}

// attente rend l'erreur du contexte, comme un pilote interrompu.
type attente struct{}

func (attente) Snapshot(ctx context.Context) (docsis.RawSnapshot, error) {
	return docsis.RawSnapshot{}, ctx.Err()
}
