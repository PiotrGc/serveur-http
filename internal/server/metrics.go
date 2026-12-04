// Les métriques du serveur, et la page /metrics que Prometheus vient lire.
// Utilisé par : server.go (qui compte les requêtes et les connexions aux endroits où il les journalise
// déjà) et cmd/serveur-http (qui crée les métriques et sert la page sur un second port).
// Aucune donnée du client n'entre dans une étiquette : ni chemin, ni IP. Seulement la méthode (parmi
// celles que le parser connaît) et le code de réponse, deux ensembles petits et fixes.
package server

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/PiotrGc/serveur-http/internal/http1"
	"github.com/PiotrGc/serveur-http/internal/metrics"
)

// Metrics regroupe les métriques du serveur. Un *Metrics nil est accepté partout et ne compte rien :
// c'est le cas sans l'option -metrics-addr.
type Metrics struct {
	requetes *metrics.CounterVec // {method, code}
	duree    *metrics.Histogram
	actives  *metrics.Gauge
	refusees *metrics.Counter
}

// NewMetrics enregistre les métriques du serveur dans r.
func NewMetrics(r *metrics.Registry) *Metrics {
	return &Metrics{
		requetes: r.CounterVec("serveur_http_requests_total",
			"Requêtes HTTP traitées, par méthode et par code de réponse.", "method", "code"),
		duree: r.Histogram("serveur_http_request_duration_seconds",
			"Durée de traitement d'une requête, de sa lecture complète à la fin de la réponse.", metrics.DefBuckets),
		actives: r.Gauge("serveur_http_connections_active",
			"Connexions en cours de traitement."),
		refusees: r.Counter("serveur_http_connections_rejected_total",
			"Connexions refusées avec 503 : serveur plein, ou trop de connexions depuis la même IP."),
	}
}

// requete compte une requête terminée. Une méthode que le parser ne connaît pas, ou l'absence de méthode
// (une requête refusée avant d'être comprise, notée « - » dans le journal), compte dans OTHER.
func (m *Metrics) requete(method string, status int, d time.Duration) {
	if m == nil {
		return
	}
	if !http1.IsKnownMethod(method) {
		method = "OTHER"
	}
	m.requetes.With(method, strconv.Itoa(status)).Inc()
	m.duree.Observe(d.Seconds())
}

// connexion ajoute delta (+1 ou -1) aux connexions actives.
func (m *Metrics) connexion(delta int64) {
	if m == nil {
		return
	}
	m.actives.Add(delta)
}

// rejet compte une connexion refusée avec 503.
func (m *Metrics) rejet() {
	if m == nil {
		return
	}
	m.refusees.Inc()
}

// MetricsHandler sert la page /metrics de r : GET ou HEAD sur /metrics, 404 ailleurs, 405 pour une autre
// méthode. Il ne demande pas de mot de passe : le port des métriques ne doit être joignable que par
// Prometheus, sur un réseau interne (jamais publié sur le PC, jamais relayé par Caddy ou Tailscale).
func MetricsHandler(r *metrics.Registry) Handler {
	return func(req *http1.Request) *http1.Response {
		// La cible peut porter une requête (« /metrics?x=1 ») : seul le chemin compte.
		chemin, _, _ := strings.Cut(req.Target, "?")
		if chemin != "/metrics" {
			return http1.ErrorResponse(404)
		}
		if req.Method != "GET" && req.Method != "HEAD" {
			resp := http1.ErrorResponse(405)
			resp.Headers["Allow"] = "GET, HEAD"
			return resp
		}
		var page bytes.Buffer
		if err := r.WriteText(&page); err != nil {
			return http1.ErrorResponse(500) // écrire dans un bytes.Buffer n'échoue pas, mais on ne le cache pas
		}
		return &http1.Response{
			Status: 200,
			Headers: map[string]string{
				"Content-Type": metrics.ContentType,
				// Une page de mesures n'est jamais réutilisable : chaque lecture doit être fraîche.
				"Cache-Control": "no-store",
			},
			Body: page.Bytes(),
		}
	}
}
