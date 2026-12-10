// Der Anmeldeserver zu den Profil-Beispielen. Ein File, keine Abhängigkeiten.
//
//   go run ./examples/profiles/login-server        # hört auf 127.0.0.1:8123
//   PORT=9000 go run ./examples/profiles/login-server
//
// GET  /login       Formular mit Benutzer und Passwort
// POST /login       prüft martin/geheim, setzt sid (Sitzungs-Cookie, HttpOnly)
//                   und remember (eine Stunde), dann /app
// GET  /app         Seite, die /api/whoami abfragt und danach localStorage
//                   (token, user) und IndexedDB (loginprobe/s/token) füllt
// GET  /api/whoami  {"loggedIn":true,"user":"martin"} nur mit gültiger sid
// GET  /logout      verwirft die Sitzung
//
// Die Sitzungen liegen im Speicher, ein Neustart macht sie ungültig. Das ist
// Absicht: geprüft wird die Browserseite, nicht ein Sitzungsspeicher.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
)

const (
	user = "martin"
	pass = "geheim"
)

var (
	mu       sync.Mutex
	sessions = map[string]string{}
	next     = 0
)

const appPage = `<!doctype html>
<meta charset="utf-8">
<title>app</title>
<h1 id="who">lade...</h1>
<pre id="dump"></pre>
<script>
fetch('/api/whoami').then(r => r.json()).then(j => {
  document.getElementById('who').textContent =
    j.loggedIn ? 'angemeldet als ' + j.user : 'nicht angemeldet';
  return j;
}).then(j => {
  if (!j.loggedIn) return;
  localStorage.setItem('token', 'tok-42');
  localStorage.setItem('user', j.user);
  return new Promise((resolve, reject) => {
    const r = indexedDB.open('loginprobe', 1);
    r.onupgradeneeded = () => r.result.createObjectStore('s');
    r.onerror = () => reject(r.error);
    r.onsuccess = () => {
      const tx = r.result.transaction('s', 'readwrite');
      tx.objectStore('s').put('idb-login', 'token');
      tx.oncomplete = resolve;
      tx.onerror = () => reject(tx.error);
    };
  });
}).then(() => new Promise(r => setTimeout(r, 200))).then(() => {
  document.getElementById('dump').textContent =
    'cookie=' + document.cookie +
    '\nlocalStorage=' + JSON.stringify(Object.assign({}, localStorage));
}).catch(e => {
  document.getElementById('who').textContent = 'FEHLER ' + e.message;
});
</script>`

const loginPage = `<!doctype html>
<meta charset="utf-8">
<title>login</title>
<form method="post" action="/login">
  <label>Benutzer <input name="user" id="user"></label>
  <label>Passwort <input name="pass" id="pass" type="password"></label>
  <button id="go" type="submit">Anmelden</button>
</form>`

func main() {
	listen := "127.0.0.1:8123"
	if p := os.Getenv("PORT"); p != "" {
		listen = "127.0.0.1:" + p
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})

	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, loginPage)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.Form.Get("user") != user || r.Form.Get("pass") != pass {
			http.Error(w, "falsch", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		next++
		sid := fmt.Sprintf("sid-%d", next)
		sessions[sid] = user
		mu.Unlock()
		// Sitzungs-Cookie: ohne Max-Age und ohne Expires, mit Absicht.
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: sid, Path: "/", HttpOnly: true})
		// Zweiter, dauerhafter Cookie, um den Unterschied zu sehen.
		http.SetCookie(w, &http.Cookie{Name: "remember", Value: "yes", Path: "/", MaxAge: 3600})
		log.Printf("login %s -> %s", user, sid)
		http.Redirect(w, r, "/app", http.StatusFound)
	})

	mux.HandleFunc("/app", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, appPage)
	})

	mux.HandleFunc("/api/whoami", func(w http.ResponseWriter, r *http.Request) {
		who := ""
		if c, err := r.Cookie("sid"); err == nil {
			mu.Lock()
			who = sessions[c.Value]
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		if who == "" {
			fmt.Fprint(w, `{"loggedIn":false}`)
			return
		}
		fmt.Fprintf(w, `{"loggedIn":true,"user":%q}`, who)
	})

	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("sid"); err == nil {
			mu.Lock()
			delete(sessions, c.Value)
			mu.Unlock()
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		http.Redirect(w, r, "/login", http.StatusFound)
	})

	log.Printf("listening on %s", listen)
	log.Fatal(http.ListenAndServe(listen, mux))
}
