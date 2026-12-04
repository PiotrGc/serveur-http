// Tests des métriques du serveur (V1.2) : les requêtes comptées par méthode et par code, la durée,
// les connexions actives et refusées, et la page /metrics servie par MetricsHandler.
package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/PiotrGc/serveur-http/internal/http1"
	"github.com/PiotrGc/serveur-http/internal/metrics"
)

// demarrerMesure lance un serveur « Hello » qui compte dans un registre neuf, et rend son adresse.
func demarrerMesure(t *testing.T, srv *Server) (string, *metrics.Registry) {
	t.Helper()
	r := metrics.NewRegistry()
	srv.Handler = Hello
	srv.Metrics = NewMetrics(r)
	srv.Logf = func(string, ...any) {} // le journal n'intéresse pas ces tests
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fini := make(chan error, 1)
	go func() { fini <- srv.Serve(ln) }()
	t.Cleanup(func() {
		ln.Close()
		<-fini
	})
	return ln.Addr().String(), r
}

// page rend la page /metrics du registre.
func page(t *testing.T, r *metrics.Registry) string {
	t.Helper()
	var sb strings.Builder
	if err := r.WriteText(&sb); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// attendreLigne attend (au plus 2 s) qu'une ligne exacte apparaisse dans la page : les compteurs sont
// mis à jour par la goroutine du serveur, parfois juste après que le client a reçu sa réponse.
func attendreLigne(t *testing.T, r *metrics.Registry, ligne string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if strings.Contains(page(t, r), ligne+"\n") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("ligne %q absente de la page :\n%s", ligne, page(t, r))
}

func TestRequetesComptees(t *testing.T) {
	addr, r := demarrerMesure(t, &Server{})
	for i := 0; i < 3; i++ {
		echanger(t, addr, "GET / HTTP/1.1\r\nHost: a\r\n\r\n")
	}
	echanger(t, addr, "HEAD / HTTP/1.1\r\nHost: a\r\n\r\n")
	echanger(t, addr, "BREW / HTTP/1.1\r\nHost: a\r\n\r\n") // méthode inconnue : 501, comptée dans OTHER
	echanger(t, addr, "n'importe quoi\r\n\r\n")             // illisible : 400, comptée dans OTHER
	attendreLigne(t, r, `serveur_http_requests_total{method="GET",code="200"} 3`)
	attendreLigne(t, r, `serveur_http_requests_total{method="HEAD",code="200"} 1`)
	attendreLigne(t, r, `serveur_http_requests_total{method="OTHER",code="501"} 1`)
	attendreLigne(t, r, `serveur_http_requests_total{method="OTHER",code="400"} 1`)
	attendreLigne(t, r, "serveur_http_request_duration_seconds_count 6")
	if strings.Contains(page(t, r), "BREW") {
		t.Error("une méthode inventée par le client ne doit jamais devenir une étiquette")
	}
}

func TestConnexionsActivesPuisFermees(t *testing.T) {
	addr, r := demarrerMesure(t, &Server{})
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	attendreLigne(t, r, "serveur_http_connections_active 1") // ouverte, sans requête encore
	conn.Close()
	attendreLigne(t, r, "serveur_http_connections_active 0")
}

func TestConnexionsRefusees(t *testing.T) {
	addr, r := demarrerMesure(t, &Server{MaxConns: 1})
	occupe, err := net.Dial("tcp", addr) // prend la seule place, sans rien envoyer
	if err != nil {
		t.Fatal(err)
	}
	defer occupe.Close()
	attendreLigne(t, r, "serveur_http_connections_active 1")
	if rep := echanger(t, addr, "GET / HTTP/1.1\r\nHost: a\r\n\r\n"); !strings.HasPrefix(rep, "HTTP/1.1 503") {
		t.Fatalf("réponse %q, attendu 503", rep)
	}
	attendreLigne(t, r, "serveur_http_connections_rejected_total 1")
}

// Sans métriques (nil), rien ne change : c'est le cas sans -metrics-addr.
func TestSansMetriques(t *testing.T) {
	addr := demarrer(t)
	if rep := echanger(t, addr, "GET / HTTP/1.1\r\nHost: a\r\n\r\n"); !strings.HasPrefix(rep, "HTTP/1.1 200") {
		t.Fatalf("réponse %q", rep)
	}
}

func TestMetricsHandler(t *testing.T) {
	r := metrics.NewRegistry()
	r.Counter("exemple_total", "Un compteur.").Add(7)
	h := MetricsHandler(r)
	requete := func(methode, cible string) *http1.Response {
		return h(&http1.Request{Method: methode, Target: cible, Proto: "HTTP/1.1", Headers: map[string]string{}})
	}

	resp := requete("GET", "/metrics")
	if resp.Status != 200 || resp.Headers["Content-Type"] != metrics.ContentType {
		t.Fatalf("GET /metrics : statut %d, Content-Type %q", resp.Status, resp.Headers["Content-Type"])
	}
	if !strings.Contains(string(resp.Body), "exemple_total 7\n") {
		t.Errorf("page :\n%s", resp.Body)
	}
	if resp := requete("GET", "/metrics?debug=1"); resp.Status != 200 {
		t.Errorf("avec une requête : statut %d", resp.Status)
	}
	if resp := requete("GET", "/"); resp.Status != 404 {
		t.Errorf("GET / : statut %d, attendu 404", resp.Status)
	}
	if resp := requete("GET", "/metricsx"); resp.Status != 404 {
		t.Errorf("GET /metricsx : statut %d, attendu 404", resp.Status)
	}
	if resp := requete("POST", "/metrics"); resp.Status != 405 || resp.Headers["Allow"] != "GET, HEAD" {
		t.Errorf("POST /metrics : statut %d, Allow %q", resp.Status, resp.Headers["Allow"])
	}
}
