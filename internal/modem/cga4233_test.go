package modem

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// fauxModem rejoue le protocole du firmware CGA4233VOO.
type fauxModem struct {
	motDePasse string
	// expireApres fait repondre 401 aux lectures apres N requetes reussies,
	// pour verifier la reconnexion.
	expireApres  int
	lectures     int
	logins       int
	dernierJeton string
	sansToken    bool // le firmware reel ne renvoie pas de champ "token"
	entetesVus   http.Header

	// Gestion : reponses des chemins enveloppes, par chemin exact.
	pages map[string]string
	// expireUneFois fait repondre « Unauthorized! » avec un statut 200 a la
	// prochaine lecture enveloppee, comme le firmware reel.
	expireUneFois bool
	jetonPage     string
	redemarrages  int
	demandes      atomic.Int32 // demandes de redemarrage recues ; atomique, la connexion coupee ne synchronise rien
	refuse        bool
	echecParams   bool
	coupe         bool // ferme la connexion sans repondre
	erreur500     bool
	formulaire    url.Values
	ecritures     []string

	// expireEn200 fait dire « Unauthorized! » en statut 200 a la prochaine
	// lecture des tables ; tables remplace leur contenu.
	expireEn200 bool
	tables      string
}

func (f *fauxModem) handler() http.Handler {
	const salt, saltWeb = "sel-modem", "sel-webui"
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/session/login", func(w http.ResponseWriter, r *http.Request) {
		f.entetesVus = r.Header.Clone()
		_ = r.ParseForm()
		switch r.Form.Get("password") {
		case "seeksalthash":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"salt":"` + salt + `","saltwebui":"` + saltWeb + `"}`))
		case derive(f.motDePasse, salt, saltWeb):
			f.logins++
			f.dernierJeton = "jeton-" + string(rune('A'+f.logins))
			http.SetCookie(w, &http.Cookie{Name: "auth", Value: f.dernierJeton, Path: "/"})
			if f.sansToken {
				_, _ = w.Write([]byte(`{"error":"ok"}`))
			} else {
				_, _ = w.Write([]byte(`{"error":"ok","token":"` + f.dernierJeton + `"}`))
			}
		default:
			_, _ = w.Write([]byte(`{"error":"MSG_LOGIN_1"}`))
		}
	})

	mux.HandleFunc("/api/v1/session/menu", func(w http.ResponseWriter, _ *http.Request) {
		// Comme le firmware VOO : barres obliques echappees.
		_, _ = w.Write([]byte(`{"error":"ok","data":{"menu":{"#\/administration\/reset":{"value":"M2_REBOOT_RESET","href":"views\/adm_reset.html","api":["v1\/reset"]}}}}`))
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`<html><script src="js/app.js?v=3"></script><script src="https://cdn.exemple/x.js"></script></html>`))
		case "/js/app.js":
			_, _ = w.Write([]byte(`function r(){ $.post("api/v1/sta_restart", {restart:"Router"}) } get("api/v1/system/ModelName"); load("pages/redemarrage.html");`))
		case "/views/adm_reset.html":
			_, _ = w.Write([]byte(`<form id="reboot-form"><script>function doReboot(){ $.post("api/v1/reset", {reboot:"Router,Wifi,VoIP,Dect,MoCA"}) }</script></form>`))
		case "/pages/redemarrage.html":
			_, _ = w.Write([]byte(`<button id="reboot">Redémarrer</button><script>$.post("api/v1/reset", {reboot:"Router"})</script>`))
		default:
			http.NotFound(w, r)
		}
	})

	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			f.ecritures = append(f.ecritures, r.URL.Path)
		}
		jeton := r.Header.Get("X-CSRF-TOKEN")
		if jeton == "" || (jeton != f.dernierJeton && jeton != f.jetonPage) || f.expireUneFois {
			f.expireUneFois = false
			_, _ = w.Write([]byte(`{"error":"error","message":"Unauthorized!"}`))
			return
		}
		switch r.URL.Path {
		case "/api/v1/session/init_page":
			f.jetonPage = "page-" + f.dernierJeton
			_, _ = w.Write([]byte(`{"error":"ok","message":"","token":"` + f.jetonPage + `"}`))
		case "/api/v1/reset":
			_ = r.ParseForm()
			f.formulaire = r.PostForm
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.demandes.Add(1)
			switch {
			case f.coupe:
				conn, _, _ := w.(http.Hijacker).Hijack()
				_ = conn.Close()
			case f.refuse:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"error","message":"MSG_REFUS"}`))
			case f.echecParams:
				// Firmware 19.3B1 : redemarre, mais repond par une erreur.
				f.redemarrages++
				_, _ = w.Write([]byte(`{"error":"error","message":"failure parameters!"}`))
			case f.erreur500:
				// Le firmware VOO redemarre parfois sans finir de repondre.
				f.redemarrages++
				w.WriteHeader(http.StatusInternalServerError)
			default:
				f.redemarrages++
				_, _ = w.Write([]byte(`{"error":"ok","message":""}`))
			}
		default:
			body, ok := f.pages[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
		}
	})

	mux.HandleFunc("/api/v1/modem/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-CSRF-TOKEN") != f.dernierJeton && f.dernierJeton != "perime" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.expireEn200 {
			f.expireEn200, f.dernierJeton = false, "perime"
		}
		if f.dernierJeton == "perime" {
			_, _ = w.Write([]byte(`{"error":"error","message":"Unauthorized!"}`))
			return
		}
		f.lectures++
		if f.tables != "" {
			_, _ = w.Write([]byte(f.tables))
			return
		}
		if f.expireApres > 0 && f.lectures > f.expireApres {
			// Une seule expiration : sinon la reconnexion retomberait
			// aussitot sur un 401 et le test ne prouverait rien.
			f.expireApres = 0
			f.dernierJeton = ""
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(reponse))
	})
	return mux
}

func derive(mdp, salt, saltWeb string) string {
	first, _ := pbkdf2.Key(sha256.New, mdp, []byte(salt), 1000, 16)
	second, _ := pbkdf2.Key(sha256.New, hex.EncodeToString(first), []byte(saltWeb), 1000, 16)
	return hex.EncodeToString(second)
}

func piloteVers(t *testing.T, f *fauxModem) *CGA4233 {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	m, err := NewCGA4233(srv.URL, "voo", f.motDePasse)
	if err != nil {
		t.Fatalf("creation: %v", err)
	}
	return m
}

func TestSequenceDAuthentificationComplete(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	m := piloteVers(t, f)

	snap, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("releve: %v", err)
	}
	if len(snap.Downstream) != 3 {
		t.Errorf("%d canaux descendants, attendu 3", len(snap.Downstream))
	}
	if f.logins != 1 {
		t.Errorf("%d authentifications, attendu 1", f.logins)
	}
}

func TestLeJetonEstReprisDuCookieQuandLaReponseNEnContientPas(t *testing.T) {
	// C'est le cas du firmware reel : pas de champ "token", seulement le
	// cookie auth. Sans ce repli, modem/* repond 401 indefiniment.
	f := &fauxModem{motDePasse: "secret", sansToken: true}
	m := piloteVers(t, f)

	if _, err := m.Snapshot(context.Background()); err != nil {
		t.Fatalf("releve: %v", err)
	}
	if m.token == "" {
		t.Error("aucun jeton recupere depuis le cookie auth")
	}
}

func TestLaSessionNEstPasRejoueeAChaqueReleve(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	m := piloteVers(t, f)

	for i := range 3 {
		if _, err := m.Snapshot(context.Background()); err != nil {
			t.Fatalf("releve %d: %v", i+1, err)
		}
	}
	if f.logins != 1 {
		t.Errorf("%d authentifications pour 3 releves, attendu 1", f.logins)
	}
}

func TestReconnexionApresExpirationDeSession(t *testing.T) {
	f := &fauxModem{motDePasse: "secret", expireApres: 1}
	m := piloteVers(t, f)

	if _, err := m.Snapshot(context.Background()); err != nil {
		t.Fatalf("premier releve: %v", err)
	}
	if _, err := m.Snapshot(context.Background()); err != nil {
		t.Fatalf("releve apres expiration: %v", err)
	}
	if f.logins != 2 {
		t.Errorf("%d authentifications, attendu 2", f.logins)
	}
}

func TestMauvaisMotDePasseEstUneErreurDAuth(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	m, _ := NewCGA4233(srv.URL, "voo", "mauvais")
	_, err := m.Snapshot(context.Background())
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("attendu ErrAuth, obtenu %v", err)
	}
	// Le message ne doit pas exposer le mot de passe essaye.
	if strings.Contains(err.Error(), "mauvais") {
		t.Errorf("le message fuit le mot de passe: %v", err)
	}
}

func TestLesEntetesExigesParLeFirmwareSontEnvoyes(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	m := piloteVers(t, f)
	if _, err := m.Snapshot(context.Background()); err != nil {
		t.Fatalf("releve: %v", err)
	}
	for _, h := range []string{"User-Agent", "X-Requested-With", "Referer"} {
		if f.entetesVus.Get(h) == "" {
			t.Errorf("en-tete %s absent", h)
		}
	}
	if f.entetesVus.Get("X-Requested-With") != "XMLHttpRequest" {
		t.Errorf("X-Requested-With = %q", f.entetesVus.Get("X-Requested-With"))
	}
}

func TestAdresseVideEstRefusee(t *testing.T) {
	if _, err := NewCGA4233("  ", "voo", "x"); err == nil {
		t.Error("une adresse vide doit etre refusee a la creation")
	}
}

func TestContexteAnnuleInterromptLeReleve(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	m := piloteVers(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Snapshot(ctx); err == nil {
		t.Error("un contexte annule doit interrompre le releve")
	}
}

func TestUnModemQuiDemarreNAccusePasLeMotDePasse(t *testing.T) {
	// Un 503 ou une page HTML pendant le demarrage du modem n'est pas un
	// refus d'identifiants ; un 401 en est un.
	for code, auth := range map[int]bool{http.StatusServiceUnavailable: false, http.StatusInternalServerError: false, http.StatusUnauthorized: true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte("<html>démarrage</html>"))
		}))
		m, _ := NewCGA4233(srv.URL, "voo", "secret")
		_, err := m.Snapshot(context.Background())
		srv.Close()
		if err == nil || errors.Is(err, ErrAuth) != auth {
			t.Errorf("HTTP %d : %v (ErrAuth attendu : %v)", code, err, auth)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>démarrage</html>"))
	}))
	defer srv.Close()
	m, _ := NewCGA4233(srv.URL, "voo", "secret")
	if _, err := m.Snapshot(context.Background()); err == nil || errors.Is(err, ErrAuth) {
		t.Errorf("page HTML : %v, attendu une erreur sans ErrAuth", err)
	}
}

func TestUneSessionExpireeEn200EstRejoueePourLesTables(t *testing.T) {
	f := &fauxModem{motDePasse: "secret"}
	m := piloteVers(t, f)
	if _, err := m.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.expireEn200 = true
	snap, err := m.Snapshot(context.Background())
	if err != nil || len(snap.Downstream) != 3 || f.logins != 2 {
		t.Errorf("%d canaux, %d authentifications, erreur %v : attendu 3, 2 et aucune", len(snap.Downstream), f.logins, err)
	}
}

func TestUneReponseSansCanalDescendantNEstPasUnReleve(t *testing.T) {
	for nom, c := range map[string]struct{ corps, forme string }{
		"vide":         {`{}`, "DSTbl absente, exDSTbl absente, USTbl absente, exUSTbl absente, ErrTbl absente"},
		"data vide":    {`{"error":"ok","message":"all values retrieved","data":{}}`, `error="ok", message="all values retrieved", DSTbl absente`},
		"tables vides": {`{"data":{"DSTbl":[],"exDSTbl":[],"USTbl":[],"exUSTbl":[],"ErrTbl":[]}}`, "DSTbl 0, exDSTbl 0"},
		"decroches": {`{"data":{"DSTbl":[{"ChannelID":"1","Frequency":"442 MHz","LockStatus":"Not Locked"}],"USTbl":[{"ChannelID":"2","Frequency":"37.2 MHz"}]}}`,
			"DSTbl 1, exDSTbl absente, USTbl 1"},
		"erreur":    {`{"error":"error","message":"busy"}`, `error="error", message="busy"`},
		"illisible": {`{"data":{"DSTbl":null}}`, "DSTbl 0"},
	} {
		f := &fauxModem{motDePasse: "secret", tables: c.corps}
		m := piloteVers(t, f)
		_, err := m.Snapshot(context.Background())
		if !errors.Is(err, ErrNoChannels) || errors.Is(err, ErrAuth) || !strings.Contains(err.Error(), c.forme) {
			t.Errorf("%s : %v", nom, err)
		}
		// L'essai suivant ouvre une session neuve et retrouve les canaux.
		f.tables = ""
		if snap, err := m.Snapshot(context.Background()); err != nil || len(snap.Downstream) != 3 || f.logins != 2 {
			t.Errorf("%s, essai suivant : %d canaux, %d authentifications, %v", nom, len(snap.Downstream), f.logins, err)
		}
	}
}

func TestLaFormeDUneReponseNeRepeteRienDePrive(t *testing.T) {
	forme := payloadShape([]byte(`{"error":"error","message":"device 00:11:22:33:44:55 busy","data":{"DSTbl":[{"SerialNumber":"SN-TEMOIN"}]}}`))
	for _, prive := range []string{"00:11:22:33:44:55", "SN-TEMOIN"} {
		if strings.Contains(forme, prive) {
			t.Errorf("%q repris dans %q", prive, forme)
		}
	}
}
