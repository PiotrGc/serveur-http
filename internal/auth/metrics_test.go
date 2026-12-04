// Tests des compteurs de mots de passe (V1.2) : chaque mauvais mot de passe est compté, et chaque
// réponse 429 aussi, qu'elle déclenche le blocage ou qu'elle tombe pendant.
package auth

import (
	"testing"

	"github.com/PiotrGc/serveur-http/internal/metrics"
)

func TestCompteursDeMotsDePasse(t *testing.T) {
	r := metrics.NewRegistry()
	g, _, h := nouveau()
	g.MaxFailures = 3
	g.Failures = r.Counter("echecs_total", "x")
	g.Blocked = r.Counter("blocages_total", "x")

	demander(h, "10.0.0.7", basic("x", "bon-mot-de-passe")) // un succès : rien à compter
	demander(h, "10.0.0.7", "")                             // sans mot de passe : la fenêtre du navigateur, pas un échec
	for i := 0; i < 3; i++ {
		demander(h, "10.0.0.7", basic("x", "faux")) // le 3e déclenche le blocage (429)
	}
	if resp := demander(h, "10.0.0.7", basic("x", "bon-mot-de-passe")); resp.Status != 429 {
		t.Fatalf("pendant le blocage : statut %d, attendu 429", resp.Status) // même le bon est refusé
	}

	if g.Failures.Value() != 3 {
		t.Errorf("échecs : %d, attendu 3", g.Failures.Value())
	}
	if g.Blocked.Value() != 2 {
		t.Errorf("réponses 429 : %d, attendu 2 (le déclenchement, puis la requête bloquée)", g.Blocked.Value())
	}
}

// Sans compteurs (nil), le Guard marche comme avant : c'est le cas sans -metrics-addr.
func TestSansCompteurs(t *testing.T) {
	_, _, h := nouveau()
	if resp := demander(h, "10.0.0.7", basic("x", "faux")); resp.Status != 401 {
		t.Fatalf("statut %d, attendu 401", resp.Status)
	}
}
