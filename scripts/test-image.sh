#!/usr/bin/env bash
# Tests de l'image Docker de serveur-http : elle est petite, durcie, le mot de passe marche, et la page
# /metrics (V1.2) répond sur son port, au format que Prometheus accepte (vérifié par promtool).
# Lancé par la CI après la construction de l'image, et à la main sous Linux avec Docker :
#   docker build -t serveur-http:test . && bash scripts/test-image.sh serveur-http:test
# Chaque test affiche OK ou ÉCHEC. Le code de sortie est le nombre d'échecs : 0 veut dire que tout passe.
set -u

image=${1:-serveur-http:test}
port=${PORT:-18080} # pas 8080 : ne pas gêner un serveur-http déjà lancé sur la machine
mport=${MPORT:-19101} # le port des métriques, publié pour le test seulement (jamais dans le homelab)
# promtool, l'outil de Prometheus qui vérifie une page de métriques. Épinglé par digest, comme dans le homelab.
prom=prom/prometheus:v3.16.0@sha256:e04987641b57704f408e31f6373ba4138ecf27cb4a165d24aabb6c38fddd0f06
nom=test-serveur-http
echecs=0

# verifier NOM CODE : affiche le résultat d'un test (CODE = le $? du test, 0 = réussi) et compte les échecs.
# Attention : aucun $(…) dans les arguments, il remettrait $? à 0 avant qu'on le lise.
verifier() {
  if [ "$2" = "0" ]; then echo "OK     $1"; else echo "ÉCHEC  $1"; echecs=$((echecs + 1)); fi
}

# Un dossier temporaire : le dossier partagé et le fichier du mot de passe. Effacé à la fin, quoi qu'il arrive.
tmp=$(mktemp -d)
trap 'docker rm -f "$nom" "$nom-refus" >/dev/null 2>&1; rm -rf "$tmp"' EXIT
mkdir "$tmp/data"
echo "bonjour depuis le conteneur" > "$tmp/data/salut.txt"
mdp=$(openssl rand -hex 16)
echo "$mdp" > "$tmp/mdp"
chmod 0644 "$tmp/mdp" # lisible par « nobody » dans le conteneur, modifiable seulement par moi

# 1. Une image « scratch » avec un binaire Go : quelques Mo.
taille=$(docker image inspect --format '{{.Size}}' "$image")
[ "$taille" -lt 15000000 ]
verifier "image de moins de 15 Mo ($((taille / 1000000)) Mo)" $?

# 2. L'image tourne avec « nobody », jamais root.
utilisateur=$(docker image inspect --format '{{.Config.User}}' "$image")
[ "$utilisateur" = "65534:65534" ]
verifier "utilisateur de l'image : 65534:65534 (trouvé : $utilisateur)" $?

# Le lancement durci, celui que reprendra Compose :
#   -p 127.0.0.1:…   le port n'est joignable que depuis cette machine ;
#   --read-only      le système de fichiers du conteneur est en lecture seule ;
#   --cap-drop ALL   aucune « capacité » Linux (pas de changement de propriétaire, pas de réseau brut…) ;
#   no-new-privileges : un programme du conteneur ne peut pas gagner de droits (setuid) ;
#   :ro              le dossier partagé et le secret sont montés en lecture seule.
# Les options après l'image remplacent le CMD : ce sont les mêmes, plus -metrics-addr.
docker run -d --name "$nom" -p "127.0.0.1:$port:8080" -p "127.0.0.1:$mport:9101" --read-only --cap-drop ALL \
  --security-opt no-new-privileges --memory 64m \
  -v "$tmp/data:/data:ro" -v "$tmp/mdp:/run/secrets/serveur_http_password:ro" "$image" \
  -lan -dir /data -password-file /run/secrets/serveur_http_password -metrics-addr :9101 >/dev/null

# Attendre que le serveur réponde (au plus 5 s).
for _ in $(seq 50); do
  curl -s -o /dev/null "http://127.0.0.1:$port/" && break
  sleep 0.1
done

# 3. Le durcissement est bien appliqué au conteneur qui tourne.
[ "$(docker inspect --format '{{.HostConfig.ReadonlyRootfs}}' "$nom")" = "true" ]
verifier "système de fichiers en lecture seule" $?
docker inspect --format '{{.HostConfig.CapDrop}}' "$nom" | grep -qw ALL
verifier "toutes les capacités Linux retirées" $?
[ "$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.RW}}{{end}}{{end}}' "$nom")" = "false" ]
verifier "dossier partagé monté en lecture seule" $?

# 4. Le port publié n'écoute que sur 127.0.0.1.
[ "$(docker port "$nom" 8080/tcp)" = "127.0.0.1:$port" ]
verifier "port publié sur 127.0.0.1 seulement" $?

# 5. Le mot de passe du secret est exigé, et il marche.
code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/salut.txt")
[ "$code" = "401" ]
verifier "sans mot de passe : 401 (reçu : $code)" $?
corps=$(curl -s -u "piotr:$mdp" "http://127.0.0.1:$port/salut.txt")
[ "$corps" = "bonjour depuis le conteneur" ]
verifier "avec le mot de passe du fichier : le contenu du fichier" $?

# 6. Le mot de passe n'apparaît jamais dans les logs du conteneur.
! docker logs "$nom" 2>&1 | grep -qF "$mdp"
verifier "mot de passe absent de docker logs" $?

# 7. Les métriques (V1.2) : la page répond sur son port, compte les requêtes et le mauvais mot de passe,
#    et promtool l'accepte. Sur le port principal, /metrics n'est qu'un chemin de fichier comme un autre.
faux=$(openssl rand -hex 16) # un mauvais mot de passe tiré au hasard : jamais de mot de passe écrit en clair
curl -s -o /dev/null -u "piotr:$faux" "http://127.0.0.1:$port/salut.txt"
curl -s "http://127.0.0.1:$mport/metrics" > "$tmp/metrics"
grep -q '^serveur_http_requests_total{method="GET",code="200"} ' "$tmp/metrics" \
  && grep -q '^serveur_http_auth_failures_total 1$' "$tmp/metrics"
verifier "page /metrics : requêtes et mauvais mot de passe comptés" $?
docker run --rm -i --network none --entrypoint promtool "$prom" check metrics < "$tmp/metrics" >/dev/null 2>&1
verifier "promtool check metrics : page valide" $?
code=$(curl -s -o /dev/null -w '%{http_code}' -u "piotr:$mdp" "http://127.0.0.1:$port/metrics")
[ "$code" = "404" ]
verifier "port principal : /metrics n'expose rien (reçu : $code)" $?
code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$mport/salut.txt")
[ "$code" = "404" ]
verifier "port des métriques : rien d'autre que /metrics (reçu : $code)" $?

# 8. docker stop envoie SIGTERM : le serveur doit s'arrêter proprement, et vite (sans attendre les 10 s au
#    bout desquelles Docker tue le processus).
debut=$(date +%s%N)
docker stop "$nom" >/dev/null
duree_ms=$((($(date +%s%N) - debut) / 1000000))
[ "$duree_ms" -lt 5000 ] && docker logs "$nom" 2>&1 | grep -q "arrêt propre terminé"
verifier "docker stop : arrêt propre en ${duree_ms} ms" $?

# 9. Un fichier de mot de passe modifiable par tous est refusé : le conteneur s'arrête en le disant.
chmod 0666 "$tmp/mdp"
docker run --name "$nom-refus" --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$tmp/data:/data:ro" -v "$tmp/mdp:/run/secrets/serveur_http_password:ro" "$image" >/dev/null 2>&1
[ "$(docker inspect --format '{{.State.ExitCode}}' "$nom-refus")" != "0" ] \
  && docker logs "$nom-refus" 2>&1 | grep -q "modifiable"
verifier "secret modifiable par tous : démarrage refusé" $?

echo
echo "$echecs échec(s)."
exit "$echecs"
