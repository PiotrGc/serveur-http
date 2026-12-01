# Image Docker de serveur-http, en deux étapes (multi-stage build) :
#   1. « build » : l'image officielle de Go compile un binaire statique ;
#   2. l'image finale part de « scratch » (vide) et ne contient QUE ce binaire : pas de shell, pas de
#      gestionnaire de paquets, rien à attaquer ni à mettre à jour en dehors de notre propre code.
# Construite et publiée par la CI (.github/workflows/ci.yml) ; à la main : docker build -t serveur-http .

# Version de Go épinglée, et l'image aussi par son empreinte (digest) : le même Dockerfile donne la même
# image dans six mois, même si le tag est republié. Alpine : l'image de compilation la plus légère à télécharger.
FROM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
# Aucune dépendance externe (pas de go.sum) : pas de « go mod download ». On copie tout le code d'un coup.
COPY . .
# CGO_ENABLED=0 : binaire statique, sans la libc du système. Indispensable dans « scratch », où il n'y a
# aucune bibliothèque. -trimpath retire les chemins de la machine de build ; -s -w, les infos de débogage.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/serveur-http ./cmd/serveur-http

FROM scratch
COPY --from=build /out/serveur-http /serveur-http
# 65534 = « nobody » : un utilisateur sans aucun droit. Donné en nombre, car « scratch » n'a pas de
# /etc/passwd pour traduire un nom.
USER 65534:65534
# Documentation seulement : c'est « -p 127.0.0.1:8080:8080 » (ou Compose) qui publie vraiment le port.
EXPOSE 8080
ENTRYPOINT ["/serveur-http"]
# Les options par défaut dans un conteneur :
#   -lan : écouter sur toutes les interfaces DU CONTENEUR (dans un conteneur, 127.0.0.1 n'est joignable que
#          depuis le conteneur lui-même), avec le mot de passe obligatoire ;
#   -dir /data : le dossier à partager, monté en lecture seule au lancement ;
#   -password-file : le secret de Compose, toujours monté à cet endroit.
CMD ["-lan", "-dir", "/data", "-password-file", "/run/secrets/serveur_http_password"]
