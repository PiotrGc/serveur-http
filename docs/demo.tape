# Démo du README : docs/demo.gif, générée par vhs (Charm), dans son image Docker officielle.
# Le binaire est monté dans /demo/serveur-http, et /demo/partage contient cours.txt.
Output docs/demo.gif
Set Shell bash
Set FontSize 18
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Dracula"
Set TypingSpeed 35ms

Hide
Type "cd /demo && export LANG=C.UTF-8 PS1='$ ' && clear" Enter
Type `envoyer() { exec 3<>/dev/tcp/127.0.0.1/8080; printf "$1" >&3; cat <&3; echo; }` Enter
Type "clear" Enter
Show

Type "./serveur-http -dir partage 2>journal.log &" Enter
Sleep 1s
Type "# une plage d'octets, comme un lecteur vidéo qui avance (206)" Enter
Type "envoyer 'GET /cours.txt HTTP/1.1\r\nHost: pc\r\nRange: bytes=0-16\r\nConnection: close\r\n\r\n'" Enter
Sleep 3s
Hide
Type "clear" Enter
Show
Type "# Content-Length ET Transfer-Encoding : refusé, contre le request smuggling" Enter
Type "envoyer 'POST / HTTP/1.1\r\nHost: pc\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\n'" Enter
Sleep 3s
Hide
Type "clear" Enter
Show
Type "# sortir du dossier partagé : /etc/passwd ne sort pas" Enter
Type "envoyer 'GET /../../etc/passwd HTTP/1.1\r\nHost: pc\r\nConnection: close\r\n\r\n'" Enter
Sleep 4s
