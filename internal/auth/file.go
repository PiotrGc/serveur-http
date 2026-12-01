// Lecture du mot de passe dans un fichier (option -password-file).
// Utilisé par : cmd/serveur-http, avec -lan. Sert surtout à Docker : un secret de Compose arrive dans le
// conteneur sous la forme d'un fichier (/run/secrets/…). Sans cette option, le mot de passe change à
// chaque démarrage du conteneur et n'apparaît que dans ses logs.
package auth

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode/utf8"
)

const (
	// minPasswordLen : la longueur des mots de passe tirés au hasard (NewPassword). Un mot de passe choisi
	// à la main est en général moins aléatoire : on ne descend pas en dessous.
	minPasswordLen = 12
	// maxPasswordFile : un mot de passe tient en une ligne. Au-delà, c'est le mauvais fichier (une image,
	// un journal…), et on ne le charge pas en mémoire.
	maxPasswordFile = 1024
)

// ReadPasswordFile lit le mot de passe : une seule ligne, sans le saut de ligne final (LF ou CRLF).
// Refuse un fichier modifiable par d'autres utilisateurs, vide, trop court ou de plusieurs lignes.
func ReadPasswordFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// Stat sur le fichier déjà ouvert, pas sur le chemin : on vérifie bien celui qu'on va lire, même si
	// quelqu'un remplace le fichier entre-temps.
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s n'est pas un fichier", path)
	}
	// 0o022 : le droit d'écriture du groupe et des autres. Quelqu'un qui peut écrire dans ce fichier peut
	// y mettre son propre mot de passe. La lecture par les autres reste permise : dans un conteneur, le
	// serveur ne tourne pas avec le propriétaire du fichier, et doit pouvoir le lire.
	// Sous Windows, Go ne voit pas les vrais droits (toujours 0666) : la vérification n'a pas de sens.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return "", fmt.Errorf("%s est modifiable par d'autres utilisateurs (droits %v) : chmod go-w %s", path, info.Mode().Perm(), path)
	}
	// LimitReader : on lit au plus maxPasswordFile+1 octets. Si on en obtient plus que maxPasswordFile,
	// le fichier est trop gros, sans l'avoir lu en entier.
	b, err := io.ReadAll(io.LimitReader(f, maxPasswordFile+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxPasswordFile {
		return "", fmt.Errorf("%s est trop gros pour un mot de passe (plus de %d octets)", path, maxPasswordFile)
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	switch {
	case password == "":
		return "", fmt.Errorf("%s est vide", path)
	case strings.ContainsAny(password, "\r\n"):
		return "", fmt.Errorf("%s doit contenir une seule ligne", path)
	// RuneCountInString compte des caractères et pas des octets : « é » compte pour 1, pas pour 2.
	case utf8.RuneCountInString(password) < minPasswordLen:
		return "", fmt.Errorf("le mot de passe de %s doit faire au moins %d caractères", path, minPasswordLen)
	}
	return password, nil
}
