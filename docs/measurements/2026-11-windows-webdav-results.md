# Client WebDAV de Windows 11 face à un serveur local — résultats

Date : 2026-11-20. Protocole suivi : `docs/measurements/2026-11-windows-webdav-protocol.md`
(sections 0 à 6 non modifiées), retiré du dépôt le 2027-01-01 avec l'outil `davprobe` : les deux
sont dans l'historique git (commit `51f4c9d`). Référence : `docs/specs/2026-11-20-retyc-desktop-design.md`,
§ 8.4 (points 1 à 5) et § 12.

Statut : M1 et M2 complètes ; M5 **partielle** (P1 seulement, dépriorisée en cours de
campagne) ; M3 et M4 en version courte (voir « Écarts au protocole »). Les journaux bruts
(sortie de `davprobe`, sorties des commandes, captures d'écran) sont restés hors dépôt,
dans le dossier de travail de la campagne ; les extraits utiles sont recopiés ici. Le mot
de passe Basic de chaque démarrage est masqué (`***`).

## 7. Résultats

Environnement : Windows 11 **Famille** (EditionID `Core`), version 25H2, build
`10.0.26200.8655`, interface en français ; hyperviseur QEMU/KVM sous libvirt (8 vCPU,
8 Gio, UEFI), disque qcow2 `discard='unmap'` ; chiffrement du disque d'origine :
**BitLocker / chiffrement de l'appareil actif, protection suspendue** (« Espace utilisé
uniquement chiffré », XTS-AES 128, « Protection désactivée », aucun protecteur de clé :
clé en clair sur le volume) ; `HiberbootEnabled` = 1 mais `powercfg /a` : veille
prolongée et démarrage rapide **non disponibles** sur cette VM (pas de `hiberfil.sys`) ;
montage **H** (`davprobe` sur l'hôte Linux, tunnel inverse SSH, `sshd` de la VM n'écoute
que sur `127.0.0.1:P`, pas sur `[::1]:P`) ; date 2026-11-20 ; opérateur : agent Claude
(Claude Code) piloté par le porteur du projet ; commit de `retyc-desktop` `06398bd`.
Comptes : `testuser` (membre de `Utilisateurs` seulement, niveau d'intégrité moyen,
`S-1-5-32-544` absent de `whoami /groups`) pour toutes les actions mesurées, dans sa
session console ; compte admin `Emm` (session SSH élevée, `S-1-16-12288` « Niveau
obligatoire élevé ») pour l'inspection.

Paramètres WebClient lus (§ 3) — lisibles par `testuser` sans admin :

| Valeur | Lue |
|---|---|
| `BasicAuthLevel` | 1 |
| `FileSizeLimitInBytes` | 50000000 |
| `FileAttributesLimitInBytes` | 1000000 |
| `ServerNotFoundCacheLifeTimeInSec` | 60 |
| `SendReceiveTimeoutInSec` | 60 |
| Autres | `AcceptOfficeAndTahoeServers`=1, `InternetServerTimeoutInSec`=30, `LocalServerTimeoutInSec`=15, `SupportLocking`=1, `ClientDebug`=0, `ServiceDebug`=0, `ServiceDllUnloadOnStop`=1, `ServiceDll`=`C:\WINDOWS\System32\webclnt.dll`. Pas de `AuthForwardServerList`. |

Mesures 1 à 4 :

| # | Mesure | Commande / action | Réputé | Résultat `127.0.0.1` | Résultat `localhost` | Remarques |
|---|---|---|---|---|---|---|
| 1.1 | Service présent, type de démarrage | `sc qc webclient` | présent, manuel avec déclencheur | **présent**, `DEMAND_START`, `NT AUTHORITY\LocalService`, dépend de `MRxDAV` ; déclencheur « personnalisé » sur le fournisseur ETW `22b6d684-fa63-4578-87c9-effcbe6643c7` | — | ni désactivé ni absent sur Famille 25H2 (§ 2 étape 5) |
| 1.2 | `sc start` sans admin | `sc.exe start webclient` | refusé | **refusé** : `OpenService échec(s) 5 : Accès refusé` | — | SDDL : `IU` = `CCLCSWLOCRRC` (pas de `RP`) |
| 1.3 | `net use` démarre le service | § 2 étape 2 | oui | **oui** : `STOPPED` → `RUNNING` ; `net use` rend la main en 3,2 s (premier accès, service à démarrer), puis erreur 67 (Basic sur HTTP refusé, cf. 2.1) | — (vu en 2.x) | service démarré même si le mappage échoue |
| 1.4 | Interface « Connecter un lecteur réseau » | § 2 étape 3 | oui | **oui** (VM redémarrée, service `STOPPED` avant, `RUNNING` après) ; échec du mappage `0x80070043` « Nom de réseau introuvable », **aucune fenêtre de saisie d'identifiants** | — | § 2 étape 4 (`\\127.0.0.1@P\DavWWWRoot` tapé dans l'Explorateur, après redémarrage) : idem, service démarré, même erreur |
| 2.1 | Basic sur HTTP (A1–A3) | `net use …` | refusé | **refusé** : `Erreur système 67` (A1, A3) | **refusé** : `Erreur système 67` (A2, A3) | `auth=` vus : `-` uniquement ; une seule requête `OPTIONS "/" status=401` par essai, jamais de requête `auth=Basic`, ni NTLM/Negotiate |
| 2.2 | Sans authentification (A4) | `net use …` | accepté | **accepté** (1,1 s, `dir R:\` OK) | accepté (A2 refait en `-auth none` : 0,6 s) | contrôle seulement : exclu par le § 8.4 |
| 2.3 | Basic sur HTTPS, certificat non importé (A5) | `net use https://…` | échec TLS | — | **échec** : `Erreur système 1244` « l'utilisateur n'a pas été authentifié » | aucune requête HTTP reçue par `davprobe` (le client abandonne après la poignée de main TLS) |
| 2.4 | Basic sur HTTPS, certificat importé (A6) | `net use https://…` | accepté | **accepté** (1,2 s) | **accepté** (0,5 s) | `OPTIONS 401 auth=-` puis `OPTIONS 200 auth=Basic` ; import dans `Cert:\CurrentUser\Root` sans admin, avec la fenêtre de confirmation « Avertissement de sécurité » ; le service `LocalService` tient bien compte de la racine **de l'utilisateur** ; pas de blocage sur la révocation |
| 2.5 | Identifiant enregistré par Windows | `cmdkey /list` | non | **non** (aucune entrée `127.0.0.1`, `localhost` ni `retyc`) | **non** | `/persistent:no`, sans `/savecred` |
| 2.6 | Délai `localhost` (IPv4 seul / double pile) | A2 avec et sans `[::1]` | repli IPv6 → IPv4 | — | 0,56 s / 0,78 s | mesuré en `-auth none` (A2 en Basic échoue avant tout délai utile) ; un seul essai chacun : **pas de délai notable** de repli |
| 3.1 | Lecture maximale (empreinte égale) | § 4 | ≤ 50 000 000 o | — | **50 000 000 o exactement** : 49 Mo et 50000000B lus, empreintes égales ; 50000001B et 100 Mo refusés **sans aucun `GET`** | message : « Impossible d'enregistrer le fichier car sa taille dépasse la limite autorisée. » |
| 3.2 | Écriture maximale (`PUT` complet + relecture égale) | § 4 | ≤ 50 000 000 o | — | **pas de plafond observé jusqu'à 100 000 000 o** : `PUT` complet (`reqlen` = taille) pour 49 000 000, 50 000 000, 50 000 001 et 100 000 000 ; contenu côté serveur vérifié égal (SHA-256 via `curl` depuis l'hôte). Relecture après remontage : égale (avec `GET resplen=` taille) pour 49 000 000 et 50 000 000 ; **impossible** au-delà (plafond de lecture 3.1) | conséquence : un fichier > 50 Mo écrit par le lecteur ne peut plus être relu par ce même lecteur |
| 4.1 | Premier accès | chrono | plusieurs s | 3,2 s (`net use` avec démarrage du service) ; 0,3 à 1,2 s ensuite | 0,3 à 0,8 s ; premier `dir R:\` : 0,08 s | WPAD : « Détecter automatiquement les paramètres » **activé** (`DefaultConnectionSettings` octet 8 = `0x09`), `WinHttpAutoProxySvc` en marche ; pas de délai de plusieurs secondes observé après le démarrage du service |
| 4.2 | Débit lecture | `Get-FileHash` 49 Mo | — | — | **≈ 27 Mo/s** (49 Mo en 1,8 s, empreinte comprise ; `GET` côté serveur : 1,0 s) | montage : H (tunnel SSH), un seul essai |
| 4.3 | Débit écriture | `Write-TestFile` 49 Mo | — | — | **≈ 13 Mo/s** (49 Mo en 3,7 s) ; 100 Mo en 6,5 s (≈ 15 Mo/s) | montage : H, un seul essai ; Windows écrit d'abord en local, puis envoie un seul `PUT` à la fermeture (`PUT` vide à la création, `LOCK`, `HEAD`, `PUT` complet, `PROPPATCH`, `UNLOCK`) |
| 4.4 | Relecture servie par un cache | journal | — | — | **oui** : deuxième lecture de 49 Mo en 0,6 s **sans `GET`** dans le journal | cache = `TfsStore` (cf. M5) |
| 4.5 | Listage 2000 entrées | `Get-ChildItem` | plafond `FileAttributesLimitInBytes` | — | **2000 entrées vues, 0,30 s** | `PROPFIND depth=1 resplen=1178545` (> 1 000 000) : le plafond réputé **ne s'applique pas** à cette taille ; 1000, 5000, 10000 non mesurés |

Mesure 5 (une ligne par emplacement trouvé ; `C` = marqueur de contenu, `N` = marqueur
de nom, `a`/`u` = ASCII / UTF-16). Configuration : `davprobe -auth basic -tls -seed 10,49
-seed-entries 10` (la seule configuration authentifiée qui monte, cf. 2.4), montage H,
`net use R: https://localhost:P/ /user:retyc *** /persistent:no` tapé dans `cmd.exe`
(console `testuser`), certificat importé dans `Cert:\CurrentUser\Root`. P2 à P5 :
**non mesuré (dépriorisé)**.

Ci-dessous, `<C>` désigne le marqueur de contenu et `<N>` le marqueur de nom (jamais
écrits d'un seul tenant dans ce document). Référence (après le mappage, avant l'étape B,
balayage complet `Find-Marker.ps1 -Root C:\`, admin élevé) : **0 occurrence** pour les
deux marqueurs (56 dossiers non parcourus, 643 fichiers illisibles, 29 min pour les deux
balayages lancés en parallèle).

« P1 » est relevé deux fois : **P1a** = liste des emplacements prioritaires vers
18:56, soit quelques secondes après l'étape F (pas les 2 minutes demandées) ; **P1b** =
recherche ciblée (voir Écarts) à 19:26-19:28, lecteur toujours monté, sans activité
depuis 18:55:39. Les colonnes P2 à P5 : **non mesuré (dépriorisé)**.

| Emplacement | Étape source (B–F, O) | P1 monté | P2 démonté | P3 session | P4 redémarrage | P5 24 h | Taille, dates, remarques |
|---|---|---|---|---|---|---|---|
| `C:\Windows\ServiceProfiles\LocalService\AppData\Local\Temp\TfsStore\Tfs_DAV\{BFA5A490-…}.bin` | B (et E) | P1a : **copie intégrale en clair** de `10MB.bin` (`C`a) ; P1b : **disparu** | non mesuré (dépriorisé) | non mesuré (dépriorisé) | non mesuré (dépriorisé) | non mesuré | 10 000 000 o, créé 18:50:08 ; SHA-256 `a06747f2…e54f` = celui de `davprobe` |
| `…\Tfs_DAV\{75892C6F-…}.bin` | B | P1a : **copie intégrale en clair** de `49MB.bin` (`C`a) ; P1b : disparu | idem | idem | idem | idem | 49 000 000 o, 18:50:09–18:50:11 ; SHA-256 `6cc44a32…332e` = celui de `davprobe` |
| `…\Tfs_DAV\{C592FE60-…}.txt` | C (fichier modifié par erreur, voir Écarts) | P1a : présent (`C`a) ; P1b : disparu | idem | idem | idem | idem | 52 o, 18:50:46–18:51:16 : contenu de `e000001.txt` après l'enregistrement accidentel |
| `…\Tfs_DAV\{2F88E4C0-…}.txt` | D | P1a : présent (`C`a) ; P1b : disparu | idem | idem | idem | idem | 23 o, `<C>-NOTEPAD` |
| `…\Tfs_DAV\{70981431-…}.txt` | E (aperçu de `<N>-003.txt`) | P1a : présent ; **P1b : toujours présent** (`C`a) | idem | idem | idem | idem | 23 o, créé 18:54:31 ; seul fichier restant à 19:28 |
| `…\Tfs_DAV\{2025661B-…}.txt` | F | P1a : présent (`C`a) ; P1b : disparu | idem | idem | idem | idem | 20 o, `<C>-PS`, 18:55:37 |
| `…\Tfs_DAV\{125792AD-…}.txt` | D (essai d'enregistrement échoué) | P1a : présent, vide ; P1b : disparu | idem | idem | idem | idem | 0 o, 18:52:05 |
| `C:\Users\testuser\AppData\Roaming\Microsoft\Windows\Recent\<N>-001.lnk`, `<N>-003.lnk` | D | P1b : `N`a, `N`u | idem | idem | idem | idem | 368 o chacun ; le `.lnk` de `-001` existe alors que ce fichier n'a jamais été enregistré |
| `…\Recent\AutomaticDestinations\5f7b5f1e01b83767.automaticDestinations-ms`, `a61657a5e5dfbdc.automaticDestinations-ms` | D | P1b : `N`a, `N`u | idem | idem | idem | idem | listes de raccourcis (Bloc-notes, Explorateur), 18:53:50 |
| `C:\Users\testuser\AppData\Local\Packages\Microsoft.WindowsNotepad_8wekyb3d8bbwe\LocalState\TabState\588bca47-….bin` | D | P1b : `N`u | idem | idem | idem | idem | 104 o ; **pas** de `C` (fichier enregistré : le contenu n'est pas gardé dans l'état des onglets) |
| `…\Microsoft.WindowsNotepad_8wekyb3d8bbwe\SystemAppData\Helium\User.dat` et `User.dat.LOG1` | D | P1b : `N`a, `N`u | idem | idem | idem | idem | ruche de l'application Bloc-notes (MRU) |
| `C:\ProgramData\Microsoft\Windows Defender\Support\MpWppTracing-20261120-171458-00000003-fffffffeffffffff.bin` | D ou F | P1b : `N`u | idem | idem | idem | idem | trace de Defender, 3,3 Mo, 19:04:44 |

Autres constats de P1 :

- `Tfs_DAV` est en ACL `SYSTEM`, `Administrateurs`, `SERVICE LOCAL` (contrôle total) :
  **illisible par `testuser`, lisible par tout administrateur** (et par tout processus
  `LocalService`). Les noms des fichiers y sont des GUID (le nom d'origine n'y est pas) ;
  le contenu y est en clair, complet, dès la première lecture (étape B : aucune
  application ouverte).
- Le cache se **vide de lui-même lecteur monté** : 7 fichiers (59 Mo) à 18:56, 1 seul
  (23 o) à 19:28 ; le dossier `Tfs_DAV` a été modifié pour la dernière fois à 19:06:30,
  soit environ 11 minutes après la dernière activité. Ce que deviennent les blocs
  libérés n'est pas mesuré (pas de recherche hors ligne ; `discard='unmap'` ; BitLocker
  « espace utilisé uniquement ») : une copie peut subsister dans l'espace libre d'un
  disque physique.
- Aucune occurrence dans `INetCache` (utilisateur ou `LocalService`), `C:\Windows\Temp`,
  `C:\Users\testuser\AppData\Local\Temp`, `C:\Windows\Prefetch`, ni dans les miniatures
  (`thumbcache_*.db`). `C:\Windows\CSC` n'existe pas.
- Recherche ciblée P1b : 13 127 fichiers, 3,07 Go, 116 s ; 274 fichiers illisibles
  (verrouillés : `NTUSER.DAT`, `UsrClass.dat`, `WebCacheV01.dat`, bases Edge/WebView,
  alias `WindowsApps`…), donc non couverts.

Extraits bruts (inspection admin, 18:56 et 18:58) :

```text
{BFA5A490-C286-4949-8E68-DCB451672FC1}.bin len=10000000 sha256=a06747f2b55b18c3916d20196d285f2194f3e7e0534b3db3f836414a6e68e54f head='<C>:10MB.bin:00000000…'
{75892C6F-17FA-4362-9AB3-657A991F675C}.bin len=49000000 sha256=6cc44a32ea80de227e865ed23c0da18bda322ee7628ee76e0b842454122e332e head='<C>:49MB.bin:00000000…'
{2F88E4C0-C680-4290-B42C-FEE7E123ACBC}.txt len=23 head='<C>-NOTEPAD'
{2025661B-9278-4A7A-A8D7-4343F844D51A}.txt len=20 head='<C>-PS..'
```

```text
### TfsStore (19:28)
…\TfsStore\Tfs_DAV\{70981431-A0B6-4B0F-86A1-AE7D051EBF40}.txt  23  2026-11-20 18:54:31  3cc8b1ca…a43d
```

Recherche hors ligne (§ 6.4) après P4 : **non faite**. Le volume C: est chiffré par
BitLocker (protection suspendue, clé en clair) : `strings` sur l'image brute ne voit que
du chiffré. Il faudrait `dislocker` avec la clé en clair (non installé, pas de `sudo` sur
l'hôte) ou déchiffrer le volume (`manage-bde -off`), décision laissée au porteur du
projet. De plus P4 n'a pas été atteint.

| Marqueur | Occurrences ASCII | Occurrences UTF-16 | Fichiers / blocs identifiés | Ambiguës (mémoire paginée, montage V) |
|---|---|---|---|---|
| contenu | non mesuré | non mesuré | — | — |
| nom | non mesuré | non mesuré | — | — |

## Extraits bruts des mesures 1 à 4

M1, `testuser`, VM juste redémarrée :

```text
SERVICE_NAME: webclient   STATE : 1 STOPPED
START_TYPE : 3 DEMAND_START   SERVICE_START_NAME : NT AUTHORITY\LocalService   DEPENDENCIES : MRxDAV
DÉMARRER LE SERVICE / PERSONNALISÉ : 22b6d684-fa63-4578-87c9-effcbe6643c7 [UUID FOURNISSEUR ETW]
D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)
=== sc start
[SC] StartService: OpenService échec(s) 5 : Accès refusé.
=== m1b (net use, Basic sur http://127.0.0.1)
=== m1b start 17:50:54,65   STATE : 1 STOPPED
L'erreur système 67 s'est produite.  Nom de réseau introuvable.
net use errorlevel=2 end 17:50:57,84   STATE : 4 RUNNING
```

Journal `davprobe` correspondant (horloge de l'hôte, ≈ 2-3 s d'avance sur la VM) :

```text
17:50:56.692795 user-agent: "DavClnt"
17:50:56.692856 OPTIONS "/" status=401 dur=7µs auth=- resplen=13
17:50:59.774928 user-agent: "Microsoft-WebDAV-MiniRedir/10.0.26200"
17:50:59.774949 OPTIONS "/" status=401 dur=5µs auth=- resplen=13
```

Les lignes A1, A2, A3 (`127.0.0.1` et `localhost`) donnent toutes exactement la même
chose : une seule requête `OPTIONS "/" status=401 auth=-` par
`Microsoft-WebDAV-MiniRedir/10.0.26200`, puis `Erreur système 67`. Windows ne renvoie
jamais la requête avec `Authorization: Basic` sur HTTP.

A5 (HTTPS, certificat non importé) : `L'erreur système 1244 s'est produite.
L'opération demandée n'a pas été effectuée car l'utilisateur n'a pas été authentifié.`
Journal vide.

A6 (HTTPS, certificat importé dans `Cert:\CurrentUser\Root`), `localhost` :

```text
18:08:23.199402 OPTIONS "/" status=401 dur=10µs auth=- resplen=13
18:08:23.201726 OPTIONS "/" status=200 dur=4µs auth=Basic resplen=0
18:08:23.381269 PROPFIND "/" status=401 dur=5µs auth=- depth=0 resplen=13
18:08:23.382145 PROPFIND "/" status=207 dur=67µs auth=Basic depth=0 resplen=520
…
18:08:23.782600 PROPFIND "/" status=207 dur=70µs auth=Basic depth=1 resplen=1422
```

`net use` affiche alors `R:  \\localhost@SSL@41673\DavWWWRoot  Web Client Network`.
Chaque nouvelle connexion recommence par un `401` sans `Authorization` (pas d'envoi
préventif).

M3 / M4 (`davprobe -auth basic -tls -seed 49,50000000B,50000001B,100 -seed-entries 2000`,
`https://localhost:P/`, console `testuser`) :

```text
first dir R:\ : 2 entries in 0,08 s
READ 49MB              1,8 s  6cc44a32ea80de227e865ed23c0da18bda322ee7628ee76e0b842454122e332e
READ 50000000B         1,6 s  186cb2ffe8f9fd63903552c83da077a3e39bf456ef42aec1e1e47007ffc8c7b2
READ 50000001B    ERREUR Impossible de lire le fichier « R:\seed\50000001B.bin » : Impossible d'enregistrer le fichier car sa taille dépasse la limite autorisée.
READ 100MB        ERREUR Impossible de lire le fichier « R:\seed\100MB.bin » : Impossible d'enregistrer le fichier car sa taille dépasse la limite autorisée.
READ 49MB              0,6 s  6cc44a32…332e   (aucun GET dans le journal)
WRITE     49000000 ok en      3,7 s  d12a4b168b97c168cb4cd4628156e0f7737ef57e773632e33ec6757eef968da1
WRITE     50000000 ok en      2,9 s  e857e9c055e359c1ce22a56264fb816a37762aa093273ad133a948018ec69e43
WRITE     50000001 ok en      4,1 s  2c7421b10d106056a5849b26edaffd3abb2454a2e5ec2f7bcf1758b26677d535
WRITE    100000000 ok en      6,5 s  451291c56d851bf0476ec0326546ee91170325a75d10b91e267aa1456c79602e
LIST entries-2000: 2000 entries in 0,30 s
```

```text
19:34:05.705178 GET "/seed/49MB.bin" status=200 dur=1.006695s auth=Basic resplen=49000000
19:34:07.347668 GET "/seed/50000000B.bin" status=200 dur=973.122ms auth=Basic resplen=50000000
19:34:19.389373 PUT "/w50000001.bin" status=201 dur=3.873649s auth=Basic reqlen=50000001 resplen=7
19:34:25.877470 PUT "/w100000000.bin" status=201 dur=6.23759s auth=Basic reqlen=100000000 resplen=7
19:34:26.050867 PROPFIND "/entries-2000" status=207 dur=12.8ms auth=Basic depth=1 resplen=1178545
```

Empreintes côté serveur (`curl -k` depuis l'hôte) : identiques aux quatre empreintes
`WRITE` ci-dessus. Relecture après remontage : `w49000000` et `w50000000` égales avec
`GET resplen=49000000` / `50000000` ; `w50000001` et `w100000000` : même erreur de
limite qu'en lecture.

## Autre constat : « Enregistrer sous » du Bloc-notes vers un nouveau fichier échoue

Contre `x/net/webdav` + `webdav.NewMemLS` (ce que sert `davprobe`), créer un nouveau
fichier depuis le Bloc-notes de Windows 11 échoue : « Le processus ne peut pas accéder au
fichier car un autre processus en a verrouillé une partie ». Séquence observée :

```text
PUT "/<N>-001.txt" status=201 (0 octet)
LOCK "/<N>-001.txt" status=200
DELETE "/<N>-001.txt" status=204
PUT "/<N>-001.txt" status=423   handler error: webdav: locked
```

Le `DELETE` supprime la ressource mais le verrou reste dans `MemLS` ; le `PUT` suivant,
sans jeton de verrou, est refusé. Un nouvel essai donne le même `423`. Écraser un fichier
existant fonctionne (`LOCK`, `PUT`, `PROPPATCH`, `UNLOCK`), et `Set-Content` /
`[IO.File]::Create` aussi (pas de `DELETE`). À vérifier sur l'adaptateur réel
(`retyc-cli/pkg/dav`) au lot 1 : c'est un parcours utilisateur courant.

## Écarts au protocole

1. Compte d'inspection : `Emm` (admin local, session SSH élevée) au lieu de `probeadmin`.
2. Montage H pour toutes les mesures ; le montage V (et donc la comparaison de débit H/V
   du § 5) n'a pas été fait. Les débits incluent le tunnel SSH.
3. M1 étape 2 a servi de premier essai « A1 » ; A1 a été refait ensuite sur un port neuf.
   Les commandes `net use` de M1/M2 ont été lancées depuis des fichiers `.cmd` posés dans
   `C:\Users\Public\m\` (mot de passe compris, supprimés après chaque ligne) ; ceci avant
   le retour à `T0`, donc sans effet sur M5. En M5, la commande `net use` a été tapée au
   clavier dans `cmd.exe`.
4. 2.6 mesuré en `-auth none` (A2 en Basic échoue en 0,3 s, avant tout délai
   significatif), un essai par variante. A5 seulement avec `localhost`.
5. `discard='unmap'` laissé tel quel (modifier la définition de la VM n'avait d'intérêt
   que pour la recherche hors ligne, non faite).
6. Chiffrement du disque **non désactivé** ; recherche hors ligne (§ 6.4) **non faite**
   (voir plus haut). Le volume est chiffré (BitLocker, protection suspendue) : pas de
   texte en clair visible sur l'image brute sans `dislocker` et la clé en clair.
7. M5 : configuration `-auth basic -tls` (A6), la seule configuration authentifiée qui
   monte ; certificat importé par `testuser` après le retour à `T0`.
8. Étape C : le Bloc-notes n'a pas été fermé (clic sur la croix non pris en compte) ; le
   `notepad` de l'étape D a rouvert la même fenêtre, et le marqueur `<C>-NOTEPAD` a été
   tapé puis enregistré (Ctrl+S) **dans `e000001.txt`** (`PUT` de 52 octets à 18:51:18).
9. Étape D : l'enregistrement de `<N>-001.txt` comme nouveau fichier a échoué deux fois
   (`423`, voir « Autre constat »). Contournement : fichier vide `<N>-003.txt` créé par
   `New-Item` (PowerShell, marqueur en morceaux), puis « Enregistrer sous » du Bloc-notes
   par-dessus (contenu `<C>-NOTEPAD` tapé au clavier, `PUT` de 23 octets).
10. Recherche sur disque : seule la **référence** est un balayage complet
    `Find-Marker -Root C:\` (lancé en parallèle pour les deux marqueurs ; sortie
    redirigée via `Format-List | Out-String -Width 4096` pour ne pas tronquer les
    chemins). Le balayage complet de P1 a été arrêté après ≈ 28 min sur demande du porteur
    (campagne trop lente) ; remplacé par une recherche **ciblée** (même méthode
    `IndexOf` sur une vue latin-1 des octets, motifs ASCII et UTF-16LE construits en
    morceaux, les deux marqueurs en une passe) sur
    `C:\Windows\ServiceProfiles\LocalService`, `C:\Users\testuser`, `C:\Windows\Temp`,
    `C:\ProgramData`, `C:\Windows\Prefetch`, plus la liste et les empreintes de
    `TfsStore`. Ce n'est pas un résultat « `-Root C:\` » au sens du § 6.2.
11. P1 relevé à deux instants (P1a quelques secondes après F, P1b 31 min après) au lieu
    d'une fois à 2 min. P2, P3, P4, P5 et l'instantané `T5` : **non mesurés
    (dépriorisés)** sur demande du porteur ; la VM n'a été ni redémarrée ni ramenée à `T0`
    après M5.
12. M3/M4 en version courte (demande du porteur) : tailles 49 Mo, 50 000 000, 50 000 001
    et 100 Mo seulement (ni 10 Mo, ni 51 Mo, ni 1024 Mo), un seul essai par mesure (pas
    trois), un seul listage (2000 entrées, sans chronométrage dans l'Explorateur). M3/M4
    ont été faites sur la même VM, après M5, sans redémarrage.
13. Vérification des écritures > 50 000 000 o : la relecture par le lecteur étant
    impossible (plafond de lecture), le contenu a été vérifié côté serveur par `curl`
    depuis l'hôte.
14. Le premier passage de M3 a perdu sa sortie (dossier de sortie absent après le retour à
    `T0`) ; refait sur un `davprobe` neuf (nouveau port, nouveau certificat). Les chiffres
    ci-dessus sont ceux du second passage ; le premier donne les mêmes verdicts (mêmes
    `GET`/`PUT`, listage 2000 entrées en 0,27 s).

Erreur factuelle relevée dans le protocole, non corrigée (je n'ai pas fait d'arrêt pour
inspection hors ligne) : §§ 1.2 et 6.3 prescrivent `shutdown /s /full /t 0`, mais
`/full` n'est pas une option valide de `shutdown` ; un arrêt complet se fait par
`shutdown /s /t 0` avec le démarrage rapide désactivé (ou indisponible, comme sur cette
VM).

## Conclusion (§ 8.4)

1. **Service** : présent sur Windows 11 Famille 25H2, en démarrage manuel avec
   déclencheur. Un utilisateur standard ne peut pas le démarrer avec `sc start` (accès
   refusé), mais **tout accès WebDAV le démarre sans admin** (`net use`, « Connecter un
   lecteur réseau », chemin `\\hôte@port\DavWWWRoot` dans l'Explorateur).
2. **Authentification** : avec le registre par défaut (`BasicAuthLevel` = 1), **Basic
   sur `http://127.0.0.1` ou `http://localhost` est refusé** (erreur 67, aucune requête
   authentifiée, aucune fenêtre d'identifiants). **Basic sur HTTPS fonctionne**, pour
   `localhost` comme pour `127.0.0.1`, dès que le certificat auto-signé est dans le
   magasin racine **de l'utilisateur** (import sans admin, mais avec une fenêtre de
   confirmation de Windows) ; sans ce certificat : erreur 1244. Sans authentification,
   le montage HTTP marche (exclu par le § 8.4). Windows n'enregistre pas l'identifiant
   (`cmdkey`) avec `/persistent:no`. Le repli WebDAV est donc utilisable **sans admin et
   sans registre, à condition que l'agent serve en HTTPS local et installe sa racine dans
   `CurrentUser\Root`** (confirmation de l'utilisateur à prévoir).
3. **Taille** : lecture plafonnée à **50 000 000 octets exactement**
   (`FileSizeLimitInBytes`), avec un message trompeur (« Impossible d'enregistrer… ») ;
   l'écriture n'est pas plafonnée (100 Mo envoyés intacts) mais un fichier > 50 Mo n'est
   ensuite plus lisible par le lecteur.
4. **Débit et dossiers** : ≈ 27 Mo/s en lecture et ≈ 13-15 Mo/s en écriture (tunnel SSH
   compris, un essai) ; relecture servie par le cache local ; un dossier de 2000 entrées
   se liste en 0,3 s même avec une réponse `PROPFIND` de 1,18 Mo (> le
   `FileAttributesLimitInBytes` réputé limitant). Démarrage du service ≈ 3 s au premier
   accès.
5. **Disque** : l'avertissement du § 12 est **confirmé**. Le client WebDAV écrit une
   **copie complète en clair** de chaque fichier lu ou écrit, dès la première lecture,
   dans `C:\Windows\ServiceProfiles\LocalService\AppData\Local\Temp\TfsStore\Tfs_DAV\`
   (lisible par tout administrateur, pas par l'utilisateur standard). Ces copies ont été
   supprimées par Windows environ 11 minutes après la dernière activité, lecteur toujours
   monté (une copie de 23 octets, liée à l'aperçu de l'Explorateur, restait après
   30 minutes) ; la persistance après démontage, déconnexion et redémarrage, et la
   présence des blocs supprimés dans l'espace libre, **n'ont pas été mesurées**. Les
   **noms** de fichiers fuient en plus dans les raccourcis `Recent`, les listes de
   raccourcis, l'état et la ruche du Bloc-notes, et une trace de Defender.
