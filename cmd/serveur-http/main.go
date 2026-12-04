// Point d'entrée du programme : lit les options, ouvre la socket, lance le serveur
// et l'arrête proprement sur Ctrl+C.
// Utilisé par : `go run ./cmd/serveur-http` ou le binaire compilé.
// Toute la logique est dans internal/ : ce fichier ne fait que brancher les morceaux.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/PiotrGc/serveur-http/internal/auth"
	"github.com/PiotrGc/serveur-http/internal/files"
	"github.com/PiotrGc/serveur-http/internal/metrics"
	"github.com/PiotrGc/serveur-http/internal/server"
)

// shutdownTimeout : le temps laissé aux réponses en cours pour finir après Ctrl+C.
const shutdownTimeout = 5 * time.Second

func main() {
	// flag : le paquet standard pour lire les options de la ligne de commande, ex. -port 9000.
	port := flag.Int("port", 8080, "port d'écoute (1 à 65535)")
	dir := flag.String("dir", ".", "dossier à partager en lecture seule")
	maxConns := flag.Int("max-conns", server.DefaultMaxConns, "nombre maximum de connexions simultanées")
	lan := flag.Bool("lan", false, "ouvrir au réseau local (Wi-Fi), avec un mot de passe tiré au hasard")
	passwordFile := flag.String("password-file", "", "avec -lan : lire le mot de passe dans ce fichier (une ligne, 12 caractères au moins) au lieu de le tirer au hasard")
	metricsAddr := flag.String("metrics-addr", "", "adresse de la page /metrics pour Prometheus (ex. :9101 dans un conteneur) ; vide = désactivée. Sans mot de passe : ce port ne doit jamais être publié")
	flag.Parse()
	// Sans -lan, il n'y a pas de mot de passe : l'option serait ignorée sans rien dire.
	if *passwordFile != "" && !*lan {
		log.Fatal("-password-file ne sert qu'avec -lan")
	}
	if *port < 1 || *port > 65535 {
		log.Fatalf("port invalide : %d", *port)
	}
	if *maxConns < 1 {
		log.Fatalf("max-conns invalide : %d", *maxConns)
	}

	// Chemin absolu, pour afficher clairement quel dossier est partagé.
	abs, err := filepath.Abs(*dir)
	if err != nil {
		log.Fatalf("dossier invalide : %v", err)
	}
	d, err := files.Open(abs)
	if err != nil {
		log.Fatalf("impossible d'ouvrir le dossier %s : %v", abs, err)
	}
	defer d.Close()

	// Les métriques, seulement avec -metrics-addr : sans l'option, le registre reste nil, toutes les
	// métriques aussi, et rien n'est mesuré ni ouvert.
	var reg *metrics.Registry
	if *metricsAddr != "" {
		reg = metrics.NewRegistry()
		reg.RegisterRuntime()
	}

	handler := server.Handler(d.Serve)
	var password string
	if *lan {
		// Ouvert au Wi-Fi : n'importe quel appareil du réseau peut se connecter, donc mot de passe
		// obligatoire. Par défaut, il change à chaque lancement : rien à retenir, rien qui traîne dans un
		// fichier. Avec -password-file (Docker), il est fixe et lu dans le secret.
		if *passwordFile != "" {
			password, err = auth.ReadPasswordFile(*passwordFile)
		} else {
			password, err = auth.NewPassword()
		}
		if err != nil {
			log.Fatalf("mot de passe : %v", err)
		}
		guard := &auth.Guard{Password: password}
		if reg != nil {
			guard.Failures = reg.Counter("serveur_http_auth_failures_total", "Mauvais mots de passe reçus.")
			guard.Blocked = reg.Counter("serveur_http_auth_blocked_total",
				"Réponses 429 : une IP bloquée après trop de mauvais mots de passe.")
		}
		handler = guard.Wrap(d.Serve)
	}

	addr := listenAddr(*lan, *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("impossible d'écouter sur %s : %v", addr, err)
	}
	printBanner(abs, *lan, *port, password, *passwordFile)

	srv := &server.Server{Handler: handler, MaxConns: *maxConns}
	var msrv *server.Server // le serveur des métriques, nil sans -metrics-addr
	if reg != nil {
		srv.Metrics = server.NewMetrics(reg)
		mln, err := net.Listen("tcp", *metricsAddr)
		if err != nil {
			log.Fatalf("impossible d'écouter sur %s pour les métriques : %v", *metricsAddr, err)
		}
		// Le même serveur HTTP, avec ses délais et ses limites, mais un autre handler. Peu de places :
		// seul Prometheus vient ici. Pas de journal : une lecture toutes les 15 s noierait les vraies requêtes.
		msrv = &server.Server{Handler: server.MetricsHandler(reg), MaxConns: 8, Logf: func(string, ...any) {}}
		go func() {
			if err := msrv.Serve(mln); err != nil {
				log.Printf("serveur des métriques : %v", err)
			}
		}()
		log.Printf("métriques pour Prometheus : http://%s/metrics (sans mot de passe : port à ne jamais publier)", mln.Addr())
	}

	// signal.NotifyContext rend un contexte qui est « annulé » quand le programme reçoit Ctrl+C
	// (os.Interrupt) ou SIGTERM (le signal de `docker stop` et de systemd). Sans ça, le programme serait
	// tué net, en coupant les téléchargements en cours. Dans un conteneur, c'est pire : le processus n°1
	// ignore les signaux qu'il n'écoute pas, donc `docker stop` attendrait 10 s avant de le tuer.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Serve tourne dans une goroutine. Le channel errc rapporte sa fin (erreur grave, ou fermeture).
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		if err != nil {
			log.Fatal(err)
		}
	case <-ctx.Done():
		log.Printf("arrêt demandé : on laisse %v aux réponses en cours", shutdownTimeout)
		sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if msrv != nil {
			msrv.Shutdown(sctx) // une page de mesures en cours d'envoi n'a rien d'important : pas de message
		}
		if err := srv.Shutdown(sctx); err != nil {
			log.Printf("arrêt forcé : des réponses n'avaient pas fini (%v)", err)
			return
		}
		log.Print("arrêt propre terminé")
	}
}

// listenAddr : 127.0.0.1 par défaut (joignable seulement depuis ce PC), 0.0.0.0 avec -lan
// (toutes les cartes réseau, donc le Wi-Fi).
func listenAddr(lan bool, port int) string {
	host := "127.0.0.1"
	if lan {
		host = "0.0.0.0"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// lanIPs rend les adresses IPv4 privées de ce PC (192.168.x.x, 10.x.x.x, 172.16-31.x.x) :
// ce sont elles qu'on tape sur le téléphone. IsPrivate exclut déjà 127.0.0.1 et les adresses publiques.
func lanIPs() []string {
	var ips []string
	// InterfaceAddrs liste les adresses de toutes les cartes réseau (Wi-Fi, Ethernet, VPN…).
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		// Assertion de type : une adresse de carte réseau est un *net.IPNet (adresse + masque).
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ips = append(ips, n.IP.String())
		}
	}
	return ips
}

// printBanner affiche ce qu'il faut savoir au lancement : dossier, adresses, mot de passe.
func printBanner(dir string, lan bool, port int, password, passwordFile string) {
	log.Printf("serveur-http partage %s (lecture seule) — Ctrl+C pour arrêter", dir)
	if !lan {
		log.Printf("sur ce PC seulement : http://127.0.0.1:%d (option -lan pour le téléphone)", port)
		return
	}
	ips := lanIPs()
	if len(ips) == 0 {
		log.Print("aucune adresse de réseau local trouvée : le PC est-il connecté au Wi-Fi ?")
	}
	for _, ip := range ips {
		log.Printf("sur le téléphone (même Wi-Fi) : http://%s:%d", ip, port)
	}
	// fmt.Print vers la sortie standard, sans la date : le mot de passe ne part pas dans le journal
	// si la sortie d'erreur est redirigée vers un fichier.
	fmt.Print(passwordNotice(password, passwordFile))
	log.Print("sans HTTPS, ce mot de passe circule en clair sur le Wi-Fi : à utiliser chez toi, pas sur un Wi-Fi public")
}

// passwordNotice : la ligne qui donne le mot de passe au lancement. Un mot de passe lu dans un fichier
// n'est jamais affiché : dans Docker, la sortie standard part dans `docker logs`, que d'autres outils
// lisent et gardent. On l'a déjà, puisqu'on l'a écrit dans le fichier.
func passwordNotice(password, passwordFile string) string {
	if passwordFile != "" {
		return fmt.Sprintf("\n  Mot de passe : celui du fichier %s   (nom d'utilisateur : n'importe lequel)\n\n", passwordFile)
	}
	return fmt.Sprintf("\n  Mot de passe : %s   (nom d'utilisateur : n'importe lequel)\n\n", password)
}
