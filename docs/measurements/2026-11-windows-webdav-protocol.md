# Client WebDAV de Windows 11 face à un serveur local — protocole de mesure

Date : 2026-11-20. Statut : protocole prêt, **non exécuté**. Référence :
`docs/specs/2026-11-20-retyc-desktop-design.md`, § 8.4 (points 1 à 5) et § 12
(cache en clair de Windows).

Légende : **[à vérifier]** = comportement réputé ou supposé, que la mesure doit
confirmer ou infirmer ; ne pas le recopier comme un résultat.

Objet : qualifier le client WebDAV de Windows 11 (service WebClient, « Connecter un
lecteur réseau », `net use`) comme **repli** de montage (§ 12), et surtout établir ce
que Windows écrit en clair sur le disque. Windows 10 est hors périmètre de cette
campagne.

## 0. Principes

- **Ordre des mesures** : M1 (service), M2 (authentification), retour à
  l'instantané propre `T0`, M5 (disque), puis M3 (taille) et M4 (débit, listages).
  M3 et M4 lisent et écrivent de gros fichiers : faites avant M5, elles rempliraient
  les caches de Windows et fausseraient la mesure du disque.
- Les mesures se font **en utilisateur standard** (`testuser`, sans droits admin),
  dans sa **session interactive** (console de la VM). Seule l'« inspection »
  (lecture seule de dossiers système, recherche du marqueur) se fait en admin, par
  SSH ou hors ligne depuis l'hôte (§ 6.4). Elle ne modifie rien et ne compte pas dans
  le résultat « sans admin ».
- **On ne modifie pas le registre machine** pour le résultat principal. Les valeurs
  `HKLM\SYSTEM\CurrentControlSet\Services\WebClient\Parameters` sont seulement lues.
  Un essai avec registre modifié peut être fait en fin de campagne, sur un instantané
  séparé, et doit être rapporté à part.
- Le serveur de test est `davprobe` (`cmd/davprobe`) : arborescence **en mémoire**,
  donc tout contenu de test retrouvé sur le disque de la VM a été écrit par Windows
  (ou par un outil lancé à la main, voir § 6.1). Côté serveur, ce sont
  `x/net/webdav` et `webdav.NewMemFS` qui répondent, pas l'arborescence de
  `retyc-cli/pkg/dav` (qui exige un client API) : seule l'authentification Basic
  est celle que l'agent livrera (`dav.BasicAuth`, `dav.GeneratePassword`). Les
  chiffres côté serveur (débit, taille des réponses `PROPFIND`) sont donc ceux de
  `x/net/webdav` + MemFS.
- Le marqueur de contenu est la chaîne `DAVPROBE` suivie de `-CANARY`. Dans ce
  document et dans les scripts, il est toujours **écrit en deux morceaux**
  (`'DAVPROBE' + '-CANARY'`), pour que ni ce document, ni un script, ni
  l'historique PowerShell ne soient des faux positifs. Le source de `davprobe` ne
  contient pas la chaîne entière (un test le vérifie sur le source) ; un `grep` sur
  les binaires Linux et Windows construits le 2026-11-20 n'a rien trouvé non plus.
  **Ne pas copier ce document dans la VM** sous une forme qui recollerait les
  morceaux.
- Chaque fichier « seedé » par `davprobe` contient, au début de chaque bloc de
  4096 octets, une ligne `<marqueur>:<nom du fichier>:<numéro de bloc>`, puis des
  octets pseudo-aléatoires déterministes. Un fragment retrouvé sur disque dit donc
  de quel fichier et de quel bloc il vient.

## 1. Préparation

### 1.1 Accès de l'opérateur

L'opérateur a deux accès à la VM :

- la **console** (affichage de la VM : `virsh` / virt-viewer, frappe de touches),
  ouverte dans la session de `testuser`. **Toutes les actions mesurées** (`net use`,
  Explorateur, Bloc-notes, scripts de M3/M4) s'y font : les lecteurs réseau sont
  propres à chaque session de connexion, et une session SSH en est une autre
  **[à vérifier : comportement du client WebDAV dans une session SSH]** ;
- un **shell SSH** (serveur OpenSSH de Windows) avec un compte **admin distinct**
  (`probeadmin`), pour l'inspection, la copie de fichiers et le tunnel (§ 1.4).
  Vérifier que la session SSH admin est élevée : `whoami /groups` doit montrer
  `Mandatory Label\High Mandatory Level` **[à vérifier]**.

Ne pas taper de commande contenant le mot de passe ou le marqueur dans une console
PowerShell de la VM qui enregistre son historique
(`%APPDATA%\Microsoft\Windows\PowerShell\PSReadLine\ConsoleHost_history.txt`) :
utiliser `cmd.exe` pour `net use`, ou accepter que cet historique soit un
emplacement connu, exclu de l'analyse.

### 1.2 VM Windows 11

- Windows 11 à jour, édition à relever (Famille / Pro / Entreprise).
- Comptes : `testuser` (standard) pour les mesures, `probeadmin` pour l'inspection.
- **Chiffrement du disque** : relever s'il est actif (Paramètres → Confidentialité
  et sécurité → Chiffrement de l'appareil, ou `manage-bde -status` en admin). S'il
  l'est, la recherche hors ligne sur l'image brute (§ 6.4) ne voit que du chiffré :
  le désactiver sur la VM de mesure, et noter l'état d'origine (il compte pour
  l'analyse de risque : le § 8.3 vise le vol du poste et la copie du disque).
- **Démarrage rapide** (Fast Startup) : relever
  `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Power\HiberbootEnabled`
  (lecture seule). Quel que soit son état, éteindre la VM avant une inspection hors
  ligne par `shutdown /s /t 0` (arrêt complet : `shutdown.exe` ne fait un arrêt
  hybride qu'avec `/hybrid`, et `/full` n'existe pas). Le bouton ACPI de
  `virsh shutdown` passe par l'arrêt du menu Démarrer, hybride si le démarrage rapide
  est actif **[à vérifier]**.
- **Disque virtuel, discard / TRIM** : relever `virsh dumpxml <vm> | grep -i discard`.
  Avec `discard='unmap'`, les blocs libérés par Windows disparaissent de l'image
  qcow2 : un fichier de cache supprimé deviendrait invisible à la recherche hors
  ligne, alors qu'il resterait sur un disque physique sans TRIM. Mesurer avec
  `discard='ignore'` (défaut de libvirt **[à vérifier]**) et le noter.
- Pas d'Office pour la campagne de base. Un passage avec Office est optionnel
  (§ 6.3, étape O).
- **Instantané « propre »** de la VM avant toute mesure (`T0`).

Relever l'environnement (console, `testuser`) :

```powershell
Get-ComputerInfo -Property OsName, OsVersion, OsBuildNumber, WindowsVersion |
    Format-List
cmd /c ver
whoami /groups | Select-String -SimpleMatch "S-1-5-32-544"   # vide = pas admin
```

### 1.3 Construire davprobe (hôte)

```bash
go build -trimpath -o /chemin/hors/depot/davprobe ./cmd/davprobe
GOOS=windows GOARCH=amd64 go build -trimpath -o /chemin/hors/depot/davprobe.exe ./cmd/davprobe
```

Options :

| Option | Effet |
|---|---|
| `-addr 127.0.0.1:0` | Adresse d'écoute, boucle locale seulement ; port 0 (défaut) = port libre, nouveau à chaque démarrage |
| `-ipv6` | Écoute aussi sur `[::1]`, même port (voir § 3, colonne `localhost`) ; l'agent, lui, n'écoute que sur `127.0.0.1` |
| `-auth none` / `-auth basic` | Sans authentification / Basic, utilisateur `retyc`, mot de passe aléatoire par démarrage, affiché une fois |
| `-seed 10,49,50000000B` | Fichiers de test sous `/seed` : nombre seul = Mo décimaux (49 = 49 000 000 octets), suffixe `B` = octets ; doublons ignorés |
| `-seed-entries N` | Dossier `/entries-N` contenant N petits fichiers |
| `-log` | Une ligne par requête sur la sortie standard : méthode, chemin, statut, durée, schéma d'authentification tenté (jamais le secret), `Depth`, `Range`, longueurs, `Destination` ; le `User-Agent` à chaque changement ; les erreurs internes du handler WebDAV |
| `-log-file f` | Même journal, ajouté au fichier `f` au lieu de la sortie standard |
| `-tls` | HTTPS avec un certificat auto-signé (127.0.0.1, ::1, localhost), **nouveau à chaque démarrage**, écrit dans `-tls-cert-out` (défaut `davprobe.cer`) |
| `-dir chemin` | Sert un dossier au lieu de la mémoire (**jamais en phase 6** : le contenu serait sur disque par construction) |

`davprobe` affiche les fichiers seedés et leur SHA-256, les identifiants, puis les
commandes `net use` exactes pour `127.0.0.1` et `localhost`.

Mémoire : `-seed 1024` garde 1 Go dans `davprobe`, avec un pic nettement plus haut
pendant la création (croissance du tampon de MemFS, jusqu'à environ 2 Go **[à
vérifier]**). Prévoir la RAM en conséquence là où `davprobe` tourne.

### 1.4 Où faire tourner davprobe

**Montage H (préféré, obligatoire pour la phase 6)** : `davprobe` tourne sur
l'**hôte Linux** ; un tunnel SSH ouvre dans la VM un port d'écoute sur
`127.0.0.1` qui mène à l'hôte. Le client WebDAV de Windows voit toujours
`http://127.0.0.1:<port>`, mais ni les fichiers seedés ni le journal ne sont dans
la mémoire ou sur le disque de la VM ; seuls les octets réellement demandés par
Windows traversent le processus `sshd` de la VM.

```bash
# Hôte : démarrer davprobe, relever le port P affiché, journal sur l'hôte.
./davprobe -auth basic -seed 10,49 -seed-entries 10 -log-file ~/mesures/run-A1.log
# Hôte : tunnel inverse, écoute ouverte dans la VM sur la boucle locale.
ssh -N -R 127.0.0.1:P:127.0.0.1:P probeadmin@<vm>
```

Dans la VM (SSH admin), vérifier les adresses réellement écoutées :
`netstat -ano -p tcp | findstr :P` et `netstat -ano -p tcpv6 | findstr :P`.
Avec `GatewayPorts no` (défaut d'OpenSSH), `sshd` peut ignorer l'adresse demandée
et écouter sur toutes les adresses de boucle locale, `[::1]` compris **[à
vérifier]**. Pour reproduire l'agent (127.0.0.1 seulement) dans la colonne
`localhost`, il faut que `[::1]:P` ne soit **pas** écouté ; sinon passer
`GatewayPorts clientspecified` dans `C:\ProgramData\ssh\sshd_config` (configuration
du banc de test, pas du client WebDAV) et redémarrer `sshd`. Pour la variante
« double pile », ajouter `-R '[::1]:P:127.0.0.1:P'`.

**Montage V (simple, pour M1 à M4)** : `davprobe.exe` copié dans `C:\davprobe\`
(SmartScreen : « Informations complémentaires » → « Exécuter quand même », ou
`Unblock-File`), lancé dans la console de `testuser`. Journal sur la sortie
standard seulement : **pas de `Tee-Object`** sur le disque de la VM (le journal
contient les chemins des fichiers `-NOM` et la commande de mappage avec le mot de
passe ; PowerShell 5.1 l'écrirait de plus en UTF-16LE). Si ce montage sert malgré
tout en phase 6 : `-seed 10,49 -seed-entries 10` seulement, et toute occurrence du
marqueur dans `pagefile.sys`, `swapfile.sys`, `hiberfil.sys` ou l'espace libre est
**ambiguë** (`davprobe` garde tous les octets seedés en mémoire dans la VM).

### 1.5 Caches du client entre deux essais

Le client WebDAV garde un cache négatif des serveurs injoignables
(`ServerNotFoundCacheLifeTimeInSec`, 60 s réputé **[à vérifier]**) et réutilise
connexions et identifiants par serveur **[à vérifier : la clé du cache inclut-elle
le port ?]**. Donc, entre deux lignes d'une matrice :

1. `net use * /delete /y` (console `testuser`) ;
2. arrêter `davprobe` (et le tunnel), le relancer avec `-addr 127.0.0.1:0` : **nouveau
   port à chaque ligne** ;
3. attendre plus de 60 s avant le mappage suivant, ou redémarrer la VM si un
   résultat semble hérité de la ligne précédente.

## 2. Mesure 1 — service WebClient sans droits admin

`testuser`, VM juste redémarrée (aucun accès WebDAV depuis le démarrage).

```powershell
sc.exe query webclient
sc.exe qc webclient              # type de démarrage
sc.exe qtriggerinfo webclient    # déclencheurs (démarrage à la demande)
sc.exe sdshow webclient          # qui a le droit de démarrer le service
Get-Service WebClient | Format-List Name, Status, StartType
```

Puis :

1. `sc.exe start webclient` en utilisateur standard → relever le résultat
   (réputé : accès refusé **[à vérifier]**).
2. Avec le service arrêté, lancer `davprobe` et exécuter la commande `net use`
   affichée → relever si le mappage réussit, le délai, et l'état du service
   ensuite (`sc.exe query webclient`). Réputé : le service est en démarrage
   manuel avec déclencheur, et un accès WebDAV le démarre sans admin
   **[à vérifier]**.
3. Redémarrer la VM, même chose par l'interface : Explorateur → Ce PC →
   « Connecter un lecteur réseau » → `http://127.0.0.1:<port>/`.
4. Redémarrer, même chose en ouvrant directement `\\127.0.0.1@<port>\DavWWWRoot`
   dans l'Explorateur.
5. Relever si le service est **désactivé** ou **absent** sur cette édition :
   Microsoft a annoncé la dépréciation du service WebClient **[à vérifier : portée
   exacte et calendrier pour Windows 11]**. Si le service manque, le repli WebDAV
   n'existe pas sur ce poste : c'est un résultat en soi.

Pour revenir à l'état « service arrêté » sans admin : redémarrer la VM.

## 3. Mesure 2 — schémas d'authentification acceptés

Lire, sans les modifier, les paramètres du client (lisibles sans admin **[à
vérifier]**) :

```powershell
Get-ItemProperty HKLM:\SYSTEM\CurrentControlSet\Services\WebClient\Parameters |
    Format-List
```

Valeurs attendues, réputées **[à vérifier]** : `BasicAuthLevel` = 1 (Basic
seulement sur SSL ; 0 = jamais, 2 = SSL et non-SSL), `FileSizeLimitInBytes` =
50 000 000, `FileAttributesLimitInBytes` = 1 000 000,
`ServerNotFoundCacheLifeTimeInSec` = 60, `SendReceiveTimeoutInSec`,
`AuthForwardServerList`. Noter toutes les valeurs présentes.

Matrice (une ligne = un démarrage de `davprobe`, nouveau port, § 1.5 entre deux
lignes, journal actif) :

| # | Serveur | URL mappée |
|---|---|---|
| A1 | `-auth basic` | `http://127.0.0.1:<port>/` |
| A2 | `-auth basic` | `http://localhost:<port>/` |
| A3 | `-auth basic` | `\\127.0.0.1@<port>\DavWWWRoot`, puis (ligne à part) `\\localhost@<port>\DavWWWRoot` |
| A4 | `-auth none` | `http://127.0.0.1:<port>/` (témoin : le client fonctionne-t-il sans authentification) |
| A5 | `-auth basic -tls` | `https://localhost:<port>/` **sans** importer le certificat (attendu : échec TLS) |
| A6 | `-auth basic -tls` | `https://localhost:<port>/` puis `https://127.0.0.1:<port>/` après import du certificat (ci-dessous) |

Pour chaque ligne relever : succès ou code d'erreur de `net use` (ex. `Erreur
système 67`, `1244`), apparition d'une fenêtre de saisie d'identifiants, et dans
le journal la colonne `auth=` (`-` = aucun en-tête `Authorization`) et le
`User-Agent`. `davprobe` n'annonce que `Basic` (`WWW-Authenticate: Basic`) : un
refus de Basic par Windows se voit comme une suite de `401` avec `auth=-`, sans
jamais de requête `auth=Basic`. Une valeur `NTLM` ou `Negotiate` serait un
envoi spontané de Windows, à noter tel quel.

**Colonne `localhost`** : `davprobe` n'écoute par défaut que sur `127.0.0.1`,
comme l'agent ; Windows résout `localhost` en `::1` d'abord **[à vérifier]**, et le
repli vers IPv4 peut ajouter un délai à chaque connexion. Mesurer A2 tel quel
(c'est ce que vivrait l'agent), puis refaire A2 avec `-ipv6` (montage V) ou le
tunnel `[::1]` (montage H) pour isoler ce délai.

Import du certificat pour A6, sans admin, dans le magasin racine **de
l'utilisateur** (Windows demande une confirmation) :

```powershell
Import-Certificate -FilePath C:\davprobe\davprobe.cer -CertStoreLocation Cert:\CurrentUser\Root
```

(Montage H : copier le `.cer` de l'hôte vers la VM par `scp`.) Chaque démarrage
avec `-tls` crée un **nouveau** certificat, donc une nouvelle racine importée :
retirer celle de l'essai avant le suivant
(`Get-ChildItem Cert:\CurrentUser\Root | Where-Object Subject -like '*davprobe*' |
Remove-Item`). **[à vérifier]** : que le service WebClient (qui tourne en
`LocalService`) tient compte du magasin racine de l'utilisateur, et qu'il ne bloque
pas sur la vérification de révocation d'un certificat sans point de distribution de
CRL.

Pour chaque essai réussi, relever aussi :

- `cmdkey /list` : Windows a-t-il enregistré l'identifiant dans le gestionnaire
  d'identification ? (avec `/persistent:no` et sans `/savecred`, réputé non
  **[à vérifier]**). Le § 8.4 exige que le secret par démarrage ne soit jamais
  écrit sur disque.
- Le mot de passe passe en clair sur la ligne de commande de `net use` : l'agent
  devra plutôt passer par l'API (`WNetAddConnection2`) — question pour le lot 1,
  pas une mesure.

## 4. Mesure 3 — taille de fichier maximale

Après la phase 6 (§ 0). Meilleure configuration de M2,
`davprobe -seed 10,49,50000000B,50000001B,51,100,1024 -log-file …`.

Lecture, sans copie locale (seul le client WebDAV peut écrire sur disque) :

```powershell
foreach ($n in '10MB','49MB','50000000B','50000001B','51MB','100MB','1024MB') {
    $p = "R:\seed\$n.bin"
    $script:h = $null
    try {
        $t = Measure-Command {
            $script:h = (Get-FileHash -Algorithm SHA256 -LiteralPath $p -ErrorAction Stop).Hash
        }
        "{0,-12} {1,8:N1} s  {2}" -f $n, $t.TotalSeconds, $script:h.ToLower()
    } catch { "{0,-12} ERREUR {1}" -f $n, $_.Exception.Message }
}
```

Une ligne n'est un succès que si l'empreinte est **égale** à celle affichée par
`davprobe` au démarrage. Réputé **[à vérifier]** : au-delà de
`FileSizeLimitInBytes`, erreur « La taille du fichier dépasse la limite
autorisée » (`0x800700DF`).

Écriture, depuis la mémoire (pas de fichier source sur disque). La fonction rend
l'empreinte de ce qu'elle a écrit ; la fermeture est explicite pour que l'échec de
l'envoi (le client WebDAV envoie à la fermeture **[à vérifier]**) remonte :

```powershell
function Write-TestFile([string]$Path, [long]$Size) {
    $buf = New-Object byte[] (1MB)
    (New-Object Random 42).NextBytes($buf)
    $sha = [Security.Cryptography.SHA256]::Create()
    $f = [IO.File]::Create($Path)
    try {
        for ($done = 0L; $done -lt $Size; $done += $n) {
            $n = [int][Math]::Min($buf.Length, $Size - $done)
            $f.Write($buf, 0, $n)
            [void]$sha.TransformBlock($buf, 0, $n, $null, 0)
        }
        $f.Flush()
        $f.Close()
    } finally { $f.Dispose() }
    [void]$sha.TransformFinalBlock($buf, 0, 0)
    -join ($sha.Hash | ForEach-Object { $_.ToString('x2') })
}
$expected = @{}
foreach ($size in 10000000, 49000000, 50000000, 50000001, 51000000, 100000000, 1024000000) {
    try {
        $t = Measure-Command { $script:sum = Write-TestFile "R:\w$size.bin" $size }
        $expected[$size] = $script:sum
        "{0,12} écrit en {1,8:N1} s" -f $size, $t.TotalSeconds
    } catch { "{0,12} ERREUR {1}" -f $size, $_.Exception.Message }
}
```

Le verdict d'écriture ne vient **pas** de l'absence d'erreur côté Windows, mais :

1. du journal de `davprobe` : un `PUT "/w<size>.bin"` avec `status=201` ou `204` et
   `reqlen=<size>` (un envoi peut échouer côté Windows avant tout `PUT`, ou être
   tronqué) ;
2. d'une relecture après remontage : `net use R: /delete`, nouveau `net use`, puis
   `Get-FileHash -LiteralPath R:\w<size>.bin -ErrorAction Stop` égal à
   `$expected[<size>]`, **et** un `GET` correspondant dans le journal avec
   `resplen=<size>` (sinon la relecture a été servie par un cache local).

## 5. Mesure 4 — débit et dossiers volumineux

Débit (avec M3, mêmes fichiers) :

- Lecture : temps de `Get-FileHash` ci-dessus (lecture complète) → Mo/s.
- Écriture : temps de `Write-TestFile` ci-dessus → Mo/s.
- Premier accès : mesurer séparément le délai du tout premier `net use` et du
  premier `dir R:\`. La détection automatique de proxy (WPAD) est réputée ajouter
  plusieurs secondes au client WebDAV **[à vérifier]** ; noter l'état de
  « Détecter automatiquement les paramètres » (Paramètres → Réseau → Proxy).
- Répéter chaque mesure 3 fois ; noter si une deuxième lecture du même fichier est
  servie sans `GET` dans le journal (signe d'un cache local).
- En montage H, le débit inclut le tunnel SSH : le noter, et refaire au moins une
  mesure en montage V pour comparer.

Dossiers volumineux : une ligne (§ 1.5) par taille, `-seed-entries 1000`, puis
2000, 5000, 10000.

```powershell
Measure-Command { (Get-ChildItem R:\entries-5000 -ErrorAction Stop).Count }
```

Relever : nombre d'entrées vues (attendu : N), durée, durée d'ouverture du dossier
dans l'Explorateur (chronomètre), et dans le journal la ligne `PROPFIND`
(`depth=`, `resplen=`). Point d'attention **[à vérifier]** :
`FileAttributesLimitInBytes` (1 000 000 octets par défaut, réputé) plafonne la
taille d'une réponse `PROPFIND`. Mesuré sous Linux, un `PROPFIND` `allprop` de
`x/net/webdav` + MemFS fait environ 590 octets par entrée (1 178 545 octets pour
2000 entrées) : un dossier de quelques milliers d'entrées pourrait dépasser ce
plafond, selon les propriétés que Windows demande. La taille par entrée de
l'adaptateur réel (`pkg/dav`) peut différer.

## 6. Mesure 5 — ce que Windows écrit en clair sur le disque

C'est la mesure principale (§ 12). Elle part de l'instantané `T0` (après M1 et M2,
§ 0), en **montage H** (§ 1.4) :

```bash
./davprobe -auth basic -seed 10,49 -seed-entries 10 -log-file ~/mesures/phase6.log
```

(ou `-auth none`, ou `-tls`, selon le résultat de M2 : la configuration qui monte
le lecteur).

### 6.1 Règles

- `davprobe` sans `-dir` (mémoire), journal sur l'hôte.
- Ne jamais copier un fichier de test vers le disque local, ne jamais taper le
  marqueur entier dans une commande.
- Deux marqueurs, recherchés séparément, en ASCII **et** en UTF-16LE (le registre,
  les `.lnk`, les bases de l'Explorateur stockent les noms en UTF-16) :
  - contenu : `'DAVPROBE' + '-CANARY'` (fichiers seedés, texte tapé) ;
  - nom : `'DAVPROBE' + '-NOM'`, porté par les noms des fichiers créés à la main
    (§ 6.3). Les noms des fichiers seedés (`10MB.bin`, `e000001.txt`) sont trop
    banals pour être recherchés.
- Le préfixe commun `DAVPROBE-` (avec le tiret) ne correspond pas au fichier
  Prefetch d'un éventuel `davprobe.exe` (`DAVPROBE.EXE-xxxxxxxx.pf`).

### 6.2 Script de recherche dans la VM

Copié par `scp` dans `C:\probe\Find-Marker.ps1`, lancé dans la session SSH
**admin élevée**. Le motif est construit en morceaux ; le script lit chaque fichier
par blocs de 4 Mio (avec recouvrement), signale les correspondances ASCII et
UTF-16LE, et liste ce qu'il n'a pas pu parcourir ou lire.

```powershell
param(
    [Parameter(Mandatory)] [string[]]$Root,
    [ValidateSet('-CANARY', '-NOM')] [string]$Suffix = '-CANARY',
    [string[]]$Exclude = @('C:\probe\')
)
$text   = 'DAVPROBE' + $Suffix
$latin1 = [Text.Encoding]::GetEncoding(28591)
$pats   = @{ ascii = $text; utf16 = $latin1.GetString([Text.Encoding]::Unicode.GetBytes($text)) }
$buf    = New-Object byte[] (4MB)
$walkErrors = @(); $unreadable = @()
foreach ($r in $Root) {
    Get-ChildItem -LiteralPath $r -Recurse -File -Force `
        -ErrorAction SilentlyContinue -ErrorVariable +walkErrors |
    Where-Object { $p = $_.FullName; -not ($Exclude | Where-Object { $p.StartsWith($_) }) } |
    ForEach-Object {
        $file = $_
        try {
            $s = [IO.File]::Open($file.FullName, 'Open', 'Read', 'ReadWrite, Delete')
        } catch { $script:unreadable += $file.FullName; return }
        try {
            $tail = ''
            while (($n = $s.Read($buf, 0, $buf.Length)) -gt 0) {
                $chunk = $tail + $latin1.GetString($buf, 0, $n)
                foreach ($kind in 'ascii', 'utf16') {
                    if ($chunk.Contains($pats[$kind])) {
                        [pscustomobject]@{ Kind = $kind; Path = $file.FullName;
                            Size = $file.Length; LastWrite = $file.LastWriteTime }
                    }
                }
                $tail = $chunk.Substring([Math]::Max(0, $chunk.Length - 2 * $pats.utf16.Length))
            }
        } catch { $script:unreadable += $file.FullName
        } finally { $s.Dispose() }
    } | Sort-Object Path, Kind -Unique
}
foreach ($e in $walkErrors) { Write-Warning "non parcouru : $($e.TargetObject)" }
foreach ($u in $unreadable) { Write-Warning "illisible : $u" }
Write-Warning ("{0} dossiers non parcourus, {1} fichiers illisibles" -f $walkErrors.Count, $unreadable.Count)
```

Usage, depuis l'hôte, le résultat restant sur l'hôte :

```bash
ssh probeadmin@<vm> 'powershell -NoProfile -ExecutionPolicy Bypass -File C:\probe\Find-Marker.ps1 -Root C:\ -Suffix -CANARY' > ~/mesures/P1-canary.txt 2>&1
```

Puis `-Suffix -NOM`. **Seul un balayage `-Root C:\` en admin élevé compte comme
résultat.** Pour un contrôle rapide en cours d'étape, viser des dossiers précis
(liste du § 6.3), en écrivant les chemins de `testuser` en toutes lettres
(`C:\Users\testuser\…`) : dans la session admin, `$env:USERPROFILE` et
`$env:LOCALAPPDATA` désignent le profil de `probeadmin`. Les fichiers verrouillés
(`pagefile.sys`, `hiberfil.sys`, `swapfile.sys`, ruches `NTUSER.DAT` /
`UsrClass.dat` de la session ouverte) restent illisibles en marche : ils sont
couverts par la recherche hors ligne (§ 6.4).

### 6.3 Déroulé

Mappage (console `testuser`) avec la configuration retenue. Avant l'étape B, faire
une recherche complète : **référence, attendu 0 résultat**.

| Étape | Action (console `testuser`) |
|---|---|
| B | Lire sans ouvrir d'application : `Get-FileHash R:\seed\10MB.bin` et `R:\seed\49MB.bin` |
| C | Ouvrir dans le Bloc-notes `R:\entries-10\e000001.txt`, le fermer sans enregistrer |
| D | Créer dans le Bloc-notes `R:\` + `DAVPROBE` + `-NOM-001.txt` (nom tapé au clavier, d'un seul tenant), y taper le marqueur de contenu suivi de `-NOTEPAD`, enregistrer, fermer |
| E | Prévisualiser `R:\seed\10MB.bin` et le fichier de D dans l'Explorateur (volet de visualisation activé), parcourir `R:\` et `R:\seed` |
| F | Écrire depuis PowerShell, sans marqueur entier dans la commande : `Set-Content -Path ('R:\' + 'DAVPROBE' + '-NOM-002.txt') -Value ('DAVPROBE' + '-CANARY-PS')` |
| O | Optionnel, si Office est installé : ouvrir, modifier, enregistrer un `.docx` créé sur `R:\` dont le texte contient le marqueur (tapé), le fermer |

Points de contrôle (une recherche `-CANARY` et une `-NOM` à chacun ; relever chaque
emplacement trouvé : chemin, taille, date de modification) :

1. **P1 — après B à F**, lecteur toujours monté, 2 minutes après la dernière
   fermeture ;
2. **P2 — après démontage** (`net use R: /delete`), puis arrêt de `davprobe` et du
   tunnel ;
3. **P3 — après fermeture de session** puis reconnexion de `testuser` ;
4. **P4 — après redémarrage** de la VM ;
5. **P5 — optionnel**, 24 h plus tard VM allumée, pour la durée de rétention.

Après P4 : `shutdown /s /t 0`, instantané `T5`, recherche hors ligne (§ 6.4).

Emplacements à inspecter en priorité (tous **[à vérifier]**, liste non exhaustive) :

| Emplacement | Ce qui y est réputé |
|---|---|
| `C:\Windows\ServiceProfiles\LocalService\AppData\Local\Temp\TfsStore\` (`Tfs_DAV`) | Cache de fichiers du redirecteur WebDAV (contenu en clair des fichiers ouverts) ; lecture réservée à l'admin |
| `C:\Windows\ServiceProfiles\LocalService\AppData\Local\Microsoft\Windows\INetCache\` | Cache WinINet du compte du service WebClient |
| `C:\Users\testuser\AppData\Local\Microsoft\Windows\INetCache\` | Cache WinINet de l'utilisateur |
| `C:\Windows\CSC\` | Fichiers hors connexion (Offline Files) — réputé concerner SMB plutôt que WebDAV |
| `C:\Users\testuser\AppData\Local\Microsoft\Windows\Explorer\thumbcache_*.db` | Miniatures et aperçus |
| `C:\Users\testuser\AppData\Roaming\Microsoft\Windows\Recent\` (`.lnk`, `AutomaticDestinations`) | Noms et chemins des fichiers ouverts |
| `C:\Users\testuser\NTUSER.DAT`, `…\AppData\Local\Microsoft\Windows\UsrClass.dat` (ShellBags, MRU) | Noms de dossiers et fichiers |
| `C:\Windows\Prefetch\*.pf` | Chemins des fichiers touchés par chaque exécutable |
| `C:\Users\testuser\AppData\Local\Packages\Microsoft.WindowsNotepad_8wekyb3d8bbwe\LocalState\TabState\` | État des onglets du Bloc-notes de Windows 11, contenu compris |
| `C:\Users\testuser\AppData\Local\Temp\`, `…\Microsoft\Office\UnsavedFiles\`, fichiers `~$*` et `~WRL*.tmp` | Fichiers temporaires et de récupération d'Office |
| `C:\ProgramData\Microsoft\Search\Data\` | Index de recherche ; réputé ne pas indexer les lecteurs réseau par défaut |
| `pagefile.sys`, `swapfile.sys`, `hiberfil.sys` | Mémoire paginée (hors ligne seulement) ; en montage H, peut contenir des octets en transit dans `sshd` |

Pour un dossier comme `TfsStore`, relever aussi la liste des fichiers et leurs
dates (`Get-ChildItem -Recurse -Force | Select FullName, Length, LastWriteTime`) :
c'est ce qui renseigne « combien de temps ».

### 6.4 Recherche hors ligne sur l'image disque (hôte)

C'est la recherche exhaustive (espace libre, fichiers verrouillés, journal NTFS
compris). VM éteinte par `shutdown /s /t 0` (§ 1.2), disque non chiffré,
`discard` relevé. Travailler sur une copie, au format brut (prévoir la place : la
taille virtuelle du disque).

```bash
set -o pipefail
export LC_ALL=C
IMG=/chemin/scratch/win11.raw
SRC=/var/lib/libvirt/images/win11.qcow2   # chemin donné par : virsh domblklist <vm>
qemu-img convert -O raw "$SRC" "$IMG"
for SUF in -CANARY -NOM; do
    M="DAVPROBE""$SUF"
    strings -a -t d -n 8 "$IMG"      | grep -F -- "$M" > "hits-ascii$SUF.txt"; echo "ascii $SUF: grep=$?"
    strings -a -t d -n 8 -e l "$IMG" | grep -F -- "$M" > "hits-utf16$SUF.txt"; echo "utf16 $SUF: grep=$?"
done
wc -l hits-*.txt
M="DAVPROBE""-CANARY"
grep -o -- "$M:[^:]*:" hits-ascii-CANARY.txt | sort | uniq -c   # blocs retrouvés par fichier
```

Code de sortie de `grep` : 0 = occurrences, 1 = aucune, 2 (ou erreur de `strings`
avec `pipefail`) = la recherche a échoué, le résultat ne vaut rien. Chaque ligne
donne le décalage (en octets) dans l'image ; pour le marqueur de contenu, la ligne
nomme aussi le fichier et le bloc : on sait quelle proportion d'un fichier a fuité.
Pour rattacher un décalage à un fichier, monter l'image en lecture seule
(`guestmount -a "$IMG" -i --ro /mnt/win11`) et refaire la recherche sur
l'arborescence (`grep -rl -a -F -- "$M" /mnt/win11`).

## 7. Résultats (à remplir)

Environnement : édition et build Windows `…`, hyperviseur `…`, chiffrement du
disque d'origine `…`, `HiberbootEnabled` `…`, `discard` `…`, montage (H / V) `…`,
date `…`, opérateur `…`, commit de `retyc-desktop` `…`.

Paramètres WebClient lus (§ 3) :

| Valeur | Lue |
|---|---|
| `BasicAuthLevel` | |
| `FileSizeLimitInBytes` | |
| `FileAttributesLimitInBytes` | |
| `ServerNotFoundCacheLifeTimeInSec` | |
| `SendReceiveTimeoutInSec` | |
| Autres | |

Mesures 1 à 4 :

| # | Mesure | Commande / action | Réputé | Résultat `127.0.0.1` | Résultat `localhost` | Remarques |
|---|---|---|---|---|---|---|
| 1.1 | Service présent, type de démarrage | `sc qc webclient` | présent, manuel avec déclencheur | | — | |
| 1.2 | `sc start` sans admin | `sc.exe start webclient` | refusé | | — | |
| 1.3 | `net use` démarre le service | § 2 étape 2 | oui | | | |
| 1.4 | Interface « Connecter un lecteur réseau » | § 2 étape 3 | oui | | | |
| 2.1 | Basic sur HTTP (A1–A3) | `net use …` | refusé | | | `auth=` vus : |
| 2.2 | Sans authentification (A4) | `net use …` | accepté | | | |
| 2.3 | Basic sur HTTPS, certificat non importé (A5) | `net use https://…` | échec TLS | | | |
| 2.4 | Basic sur HTTPS, certificat importé (A6) | `net use https://…` | accepté | | | |
| 2.5 | Identifiant enregistré par Windows | `cmdkey /list` | non | | | |
| 2.6 | Délai `localhost` (IPv4 seul / double pile) | A2 avec et sans `-ipv6` | repli IPv6 → IPv4 | — | s / s | |
| 3.1 | Lecture maximale (empreinte égale) | § 4 | ≤ 50 000 000 o | | | |
| 3.2 | Écriture maximale (`PUT` complet + relecture égale) | § 4 | ≤ 50 000 000 o | | | message d'erreur : |
| 4.1 | Premier accès | chrono | plusieurs s | | | WPAD : |
| 4.2 | Débit lecture | `Get-FileHash` 49 Mo | — | Mo/s | Mo/s | montage : |
| 4.3 | Débit écriture | `Write-TestFile` 49 Mo | — | Mo/s | Mo/s | montage : |
| 4.4 | Relecture servie par un cache | journal | — | | | |
| 4.5 | Listage 1000 / 2000 / 5000 / 10000 entrées | `Get-ChildItem` | plafond `FileAttributesLimitInBytes` | | | `resplen=` : |

Mesure 5 (une ligne par emplacement trouvé ; `C` = marqueur de contenu, `N` = marqueur
de nom, `a`/`u` = ASCII / UTF-16) :

| Emplacement | Étape source (B–F, O) | P1 monté | P2 démonté | P3 session | P4 redémarrage | P5 24 h | Taille, dates, remarques |
|---|---|---|---|---|---|---|---|
| | | | | | | | |

Recherche hors ligne (§ 6.4) après P4 :

| Marqueur | Occurrences ASCII | Occurrences UTF-16 | Fichiers / blocs identifiés | Ambiguës (mémoire paginée, montage V) |
|---|---|---|---|---|
| contenu | | | | |
| nom | | | | |

Conclusion à rapporter au porteur du projet (§ 8.4) : le repli WebDAV est-il
utilisable sans admin et sans registre (oui / non / à quelles conditions), et
l'avertissement du § 12 est-il confirmé (cache en clair persistant : où, combien de
temps, survit-il au démontage et au redémarrage) ?

## 8. Points ouverts

- Le § 8.4 renvoie à une « question ouverte Q1, § 12 » qui n'existe pas dans la
  spec : le sujet correspond au point « Cache en clair de Windows » du § 12.
- Si Basic est refusé sur `http://127.0.0.1` (réputé), le lot 1 doit choisir entre :
  HTTPS local avec un certificat que l'agent installe dans le magasin de
  l'utilisateur (mesure 2.4), un autre schéma que `x/net/webdav` + `pkg/dav` ne
  fournissent pas aujourd'hui (Digest, NTLM), ou l'absence d'authentification (exclue
  par le § 8.4).
- Passage du secret à Windows : ligne de commande de `net use` (visible des autres
  processus de la session) ou `WNetAddConnection2` ; à trancher au lot 1.
- L'agent n'écoute que sur `127.0.0.1` ; si la mesure 2.6 montre un délai notable
  pour `localhost`, il devra monter par `127.0.0.1` (ou écouter aussi sur `[::1]`).
