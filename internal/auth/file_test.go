// Tests de ReadPasswordFile : le mot de passe lu dans un fichier (option -password-file, pour Docker).
package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ecrire crée un fichier de mot de passe dans un dossier temporaire et rend son chemin.
func ecrire(t *testing.T, contenu string, droits os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mdp")
	if err := os.WriteFile(path, []byte(contenu), droits); err != nil {
		t.Fatal(err)
	}
	// WriteFile applique le umask du système : Chmod force les droits voulus par le test.
	if err := os.Chmod(path, droits); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestFichierMotDePasse : une seule ligne, lue telle quelle. Le saut de ligne final (ajouté par echo ou
// par un éditeur, en LF ou en CRLF) ne fait pas partie du mot de passe.
func TestFichierMotDePasse(t *testing.T) {
	for _, contenu := range []string{"correct-horse-42", "correct-horse-42\n", "correct-horse-42\r\n"} {
		got, err := ReadPasswordFile(ecrire(t, contenu, 0o600))
		if err != nil || got != "correct-horse-42" {
			t.Errorf("fichier %q : %q, %v ; attendu correct-horse-42", contenu, got, err)
		}
	}
	// Les espaces font partie du mot de passe : on ne les retire pas.
	if got, _ := ReadPasswordFile(ecrire(t, " douze caractères \n", 0o600)); got != " douze caractères " {
		t.Errorf("espaces retirés : %q", got)
	}
}

// TestFichierMotDePasseRefuse : chaque cas refusé, avec un message qui dit pourquoi.
func TestFichierMotDePasseRefuse(t *testing.T) {
	cas := []struct {
		nom, contenu, motif string
	}{
		{"vide", "", "vide"},
		{"une ligne vide", "\n", "vide"},
		{"trop court (11 caractères)", "onzecaracte\n", "12 caractères"},
		{"deux lignes", "premiere-ligne\nseconde-ligne\n", "une seule ligne"},
		{"trop gros", strings.Repeat("a", 1025), "trop gros"},
	}
	for _, c := range cas {
		_, err := ReadPasswordFile(ecrire(t, c.contenu, 0o600))
		if err == nil || !strings.Contains(err.Error(), c.motif) {
			t.Errorf("%s : erreur %v, attendu un refus qui contient %q", c.nom, err, c.motif)
		}
	}
	if _, err := ReadPasswordFile(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("fichier absent accepté")
	}
	if _, err := ReadPasswordFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "pas un fichier") {
		t.Errorf("dossier : erreur %v, attendu « pas un fichier »", err)
	}
}

// TestFichierMotDePasseDroits : un fichier que d'autres utilisateurs peuvent MODIFIER est refusé (ils
// pourraient y mettre leur propre mot de passe). La lecture par les autres est permise : dans un conteneur,
// le serveur tourne avec un autre utilisateur que le propriétaire du fichier, qui doit pouvoir le lire.
// Sous Windows, les droits Unix n'existent pas (Go y voit toujours 0666) : le test ne tourne que sous
// Linux, donc dans la CI.
func TestFichierMotDePasseDroits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("droits Unix : testé sous Linux (CI)")
	}
	for _, droits := range []os.FileMode{0o600, 0o644, 0o444} {
		if _, err := ReadPasswordFile(ecrire(t, "correct-horse-42\n", droits)); err != nil {
			t.Errorf("droits %v refusés : %v", droits, err)
		}
	}
	for _, droits := range []os.FileMode{0o666, 0o620, 0o602} {
		_, err := ReadPasswordFile(ecrire(t, "correct-horse-42\n", droits))
		if err == nil || !strings.Contains(err.Error(), "modifiable") {
			t.Errorf("droits %v : erreur %v, attendu un refus « modifiable »", droits, err)
		}
	}
}
