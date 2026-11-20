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

- Tout se fait **en utilisateur standard** (sans droits admin), sauf les étapes
  marquées « inspection » : lecture seule de dossiers système, faite depuis un compte
  admin distinct ou, mieux, hors ligne depuis l'hôte (§ 6.4). L'inspection ne modifie
  rien et ne compte pas dans le résultat « sans admin ».
- **On ne modifie pas le registre machine** pour le résultat principal. Les valeurs
  `HKLM\SYSTEM\CurrentControlSet\Services\WebClient\Parameters` sont seulement lues.
  Un essai avec registre modifié peut être fait en fin de campagne, sur un instantané
  séparé, et doit être rapporté à part.
- Le serveur de test est `davprobe` (`cmd/davprobe`) : arborescence **en mémoire**
  par défaut, donc tout contenu de test retrouvé sur le disque a été écrit par
  Windows (ou par un outil lancé à la main, voir § 6.1).
- Le marqueur de contenu est la chaîne `DAVPROBE` suivie de `-CANARY`. Dans ce
  document et dans les scripts, il est toujours **écrit en deux morceaux**
  (`'DAVPROBE' + '-CANARY'`), pour que ni ce document, ni un script, ni
  l'historique PowerShell ne soient des faux positifs. Le binaire `davprobe.exe` ne
  contient pas la chaîne entière (vérifié par un test). **Ne pas copier ce document
  dans la VM** sous une forme qui recollerait les morceaux.
- Chaque fichier « seedé » par `davprobe` contient, au début de chaque bloc de
  4096 octets, une ligne `<marqueur>:<nom du fichier>:<numéro de bloc>`, puis des
  octets pseudo-aléatoires déterministes. Un fragment retrouvé sur disque dit donc
  de quel fichier et de quel bloc il vient.

## 1. Préparation

### 1.1 Sur l'hôte (Linux)

```bash
GOOS=windows GOARCH=amd64 go build -o /chemin/hors/depot/davprobe.exe ./cmd/davprobe
```

Copier `davprobe.exe` dans la VM, par exemple dans `C:\davprobe\` (dossier créé par
l'utilisateur standard ; tout fichier sous ce dossier est un emplacement connu,
exclu de l'analyse).

### 1.2 VM Windows 11

- Windows 11 à jour, édition à relever (Famille / Pro / Entreprise), 8 Go de RAM
  conseillés (`-seed 1024` garde 1 Go en mémoire dans `davprobe`).
- Un compte **utilisateur standard** (`testuser`) pour les mesures, un compte admin
  distinct pour l'inspection.
- **Chiffrement du disque** : relever s'il est actif (Paramètres → Confidentialité
  et sécurité → Chiffrement de l'appareil, ou `manage-bde -status` en admin). S'il
  l'est, la recherche hors ligne sur l'image brute (§ 6.4) ne voit que du chiffré :
  la désactiver sur la VM de mesure, et noter l'état d'origine (il compte pour
  l'analyse de risque : le § 8.3 vise le vol du poste et la copie du disque).
- Pas d'Office pour la campagne de base. Un passage avec Office est optionnel
  (§ 6.3, étape O).
- **Instantané « propre »** de la VM avant toute mesure (nommé `T0`). La phase de
  recherche sur disque (§ 6) repart de cet instantané.

Relever l'environnement (PowerShell, utilisateur standard) :

```powershell
Get-ComputerInfo -Property OsName, OsVersion, OsBuildNumber, WindowsVersion |
    Format-List
cmd /c ver
whoami /groups | Select-String -SimpleMatch "S-1-5-32-544"   # vide = pas admin
```

### 1.3 Lancer davprobe

SmartScreen peut bloquer un exécutable non signé téléchargé : « Informations
complémentaires » → « Exécuter quand même », ou `Unblock-File C:\davprobe\davprobe.exe`.

```powershell
cd C:\davprobe
.\davprobe.exe -auth basic -seed 10,49,50000000B,50000001B,51,100,1024 -log |
    Tee-Object -FilePath C:\davprobe\davprobe.log
```

`davprobe` affiche les fichiers créés sous `/seed` avec leur SHA-256, l'utilisateur
(`retyc`) et le mot de passe aléatoire de ce démarrage, puis les commandes
`net use` exactes pour `127.0.0.1` et `localhost`. Le port change à chaque démarrage
(`-addr 127.0.0.1:0`) ; on peut le fixer (`-addr 127.0.0.1:18080`) pour réutiliser
les mêmes commandes.

Options utiles :

| Option | Effet |
|---|---|
| `-auth none` / `-auth basic` | Sans authentification / Basic, mot de passe aléatoire par démarrage (code d'authentification de `retyc-cli/pkg/dav`, celui que l'agent livrera) |
| `-seed 10,49,50000000B` | Fichiers de test sous `/seed` : nombre seul = Mo décimaux (49 = 49 000 000 octets), suffixe `B` = octets |
| `-seed-entries N` | Dossier `/entries-N` contenant N petits fichiers |
| `-log` | Une ligne par requête : méthode, chemin, statut, durée, schéma d'authentification tenté (jamais le secret), `Depth`, `Range`, longueurs, `Destination` ; et le `User-Agent` à chaque changement |
| `-tls` | HTTPS avec un certificat auto-signé (127.0.0.1, ::1, localhost), écrit dans `-tls-cert-out` (défaut `davprobe.cer`) |
| `-dir C:\chemin` | Sert un dossier au lieu de la mémoire (**à éviter en phase 6** : le contenu serait sur disque par construction) |

Le journal `davprobe.log` contient des noms de fichiers : c'est voulu pour un outil
de test, et c'est un emplacement connu à ignorer dans la recherche.

## 2. Mesure 1 — service WebClient sans droits admin

Utilisateur standard, VM juste démarrée (aucun accès WebDAV depuis le démarrage).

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
3. Même chose par l'interface : Explorateur → Ce PC → « Connecter un lecteur
   réseau » → `http://127.0.0.1:<port>/`.
4. Même chose en ouvrant directement `\\127.0.0.1@<port>\DavWWWRoot` dans
   l'Explorateur.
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
50 000 000, `FileAttributesLimitInBytes` = 1 000 000, `SendReceiveTimeoutInSec`,
`ServerNotFoundCacheLifeTimeInSec`, `AuthForwardServerList`. Noter toutes les
valeurs présentes, y compris celles qui ne sont pas listées ici.

Matrice à remplir (un démarrage de `davprobe` par ligne, `-log` actif) :

| # | Serveur | URL mappée |
|---|---|---|
| A1 | `-auth basic` | `http://127.0.0.1:<port>/` |
| A2 | `-auth basic` | `http://localhost:<port>/` |
| A3 | `-auth basic` | `\\127.0.0.1@<port>\DavWWWRoot` et `\\localhost@<port>\DavWWWRoot` |
| A4 | `-auth none` | `http://127.0.0.1:<port>/` (témoin : le client fonctionne-t-il sans authentification) |
| A5 | `-auth basic -tls` | `https://localhost:<port>/` **sans** importer le certificat (attendu : échec TLS) |
| A6 | `-auth basic -tls` | `https://localhost:<port>/` et `https://127.0.0.1:<port>/` après import du certificat (ci-dessous) |

Pour chaque ligne relever : succès ou code d'erreur de `net use` (ex. `Erreur
système 67`, `1244`, `0x800704...`), apparition d'une fenêtre de saisie
d'identifiants, et dans `davprobe.log` la colonne `auth=` (schéma réellement
envoyé : `-` = rien, `Basic`, `NTLM`, `Negotiate`…) et le `User-Agent`.
`davprobe` n'offre que `Basic` : si Windows tente `NTLM` ou `Negotiate`, c'est
qu'il refuse Basic et cherche un autre schéma.

Import du certificat pour A6, sans admin, dans le magasin racine **de
l'utilisateur** (Windows demande une confirmation) :

```powershell
Import-Certificate -FilePath C:\davprobe\davprobe.cer -CertStoreLocation Cert:\CurrentUser\Root
```

**[à vérifier]** : que le service WebClient (qui tourne en `LocalService`) tient
compte du magasin racine de l'utilisateur, et qu'il ne bloque pas sur la
vérification de révocation d'un certificat sans point de distribution de CRL. Après
la mesure, retirer le certificat (`certmgr.msc` utilisateur, ou
`Get-ChildItem Cert:\CurrentUser\Root | Where-Object Subject -like '*davprobe*' |
Remove-Item`).

Pour chaque essai réussi, relever aussi :

- `cmdkey /list` : Windows a-t-il enregistré l'identifiant dans le gestionnaire
  d'identification ? (avec `/persistent:no` et sans `/savecred`, réputé non
  **[à vérifier]**). Le § 8.4 exige que le secret par démarrage ne soit jamais
  écrit sur disque.
- Le mot de passe passe en clair sur la ligne de commande de `net use` : noter que
  l'agent devra plutôt passer par l'API (`WNetAddConnection2`) — question pour le
  lot 1, pas une mesure.

## 4. Mesure 3 — taille de fichier maximale

Prérequis : un mappage qui fonctionne (meilleure ligne de la mesure 2), `davprobe`
lancé avec `-seed 10,49,50000000B,50000001B,51,100,1024`. Effectuer cette mesure
**après** la phase 6 (elle remplit les caches de Windows).

Lecture, sans copie locale (seul le client WebDAV peut écrire sur disque) :

```powershell
foreach ($n in '10MB','49MB','50000000B','50000001B','51MB','100MB','1024MB') {
    $p = "R:\seed\$n.bin"
    try {
        $t = Measure-Command { $script:h = (Get-FileHash -Algorithm SHA256 $p).Hash }
        "{0,-12} OK  {1,8:N1} s  {2}" -f $n, $t.TotalSeconds, $h.ToLower()
    } catch { "{0,-12} ERREUR {1}" -f $n, $_.Exception.Message }
}
```

Comparer chaque empreinte à celle affichée par `davprobe` au démarrage. Réputé
**[à vérifier]** : au-delà de `FileSizeLimitInBytes`, erreur « La taille du fichier
dépasse la limite autorisée » (`0x800700DF`).

Écriture, depuis la mémoire (pas de fichier source sur disque) :

```powershell
function Write-TestFile([string]$Path, [long]$Size) {
    $buf = New-Object byte[] (1MB)
    (New-Object Random 42).NextBytes($buf)
    $f = [IO.File]::Create($Path)
    try {
        for ($done = 0L; $done -lt $Size; $done += $n) {
            $n = [int][Math]::Min($buf.Length, $Size - $done)
            $f.Write($buf, 0, $n)
        }
    } finally { $f.Dispose() }
}
foreach ($size in 10000000, 49000000, 50000000, 50000001, 51000000, 100000000, 1024000000) {
    try {
        $t = Measure-Command { Write-TestFile "R:\w$size.bin" $size }
        "{0,12} OK  {1,8:N1} s  taille lue : {2}" -f $size, $t.TotalSeconds, (Get-Item "R:\w$size.bin").Length
    } catch { "{0,12} ERREUR {1}" -f $size, $_.Exception.Message }
}
```

Contrôler dans `davprobe.log` le `PUT` correspondant (`reqlen=`, statut) : un échec
peut survenir côté Windows avant tout envoi, ou après un envoi complet.

## 5. Mesure 4 — débit et dossiers volumineux

Débit (après la mesure 3, mêmes fichiers) :

- Lecture : temps de `Get-FileHash` ci-dessus (lecture complète) → Mo/s.
- Écriture : temps de `Write-TestFile` ci-dessus → Mo/s.
- Premier accès : mesurer séparément le délai du tout premier `net use` et du
  premier `dir R:\`. La détection automatique de proxy (WPAD) est réputée ajouter
  plusieurs secondes au client WebDAV **[à vérifier]** ; noter l'état de
  « Détecter automatiquement les paramètres » (Paramètres → Réseau → Proxy).
- Répéter chaque mesure 3 fois ; noter si la deuxième lecture d'un même fichier est
  servie sans `GET` dans `davprobe.log` (signe d'un cache local).

Dossiers volumineux : un démarrage de `davprobe` par taille,
`-seed-entries 1000`, puis 2000, 5000, 10000.

```powershell
Measure-Command { (Get-ChildItem R:\entries-5000).Count }
```

Relever : nombre d'entrées vues (attendu : N), durée, durée d'ouverture du dossier
dans l'Explorateur (chronomètre), et dans `davprobe.log` la ligne `PROPFIND`
(`depth=`, `resplen=`). Point d'attention **[à vérifier]** :
`FileAttributesLimitInBytes` (1 000 000 octets par défaut, réputé) plafonne la
taille d'une réponse `PROPFIND`. Mesuré sous Linux, un `PROPFIND` `allprop` de
`x/net/webdav` fait environ 590 octets par entrée (1 178 545 octets pour 2000
entrées) : un dossier de quelques milliers d'entrées pourrait dépasser ce plafond,
selon les propriétés que Windows demande.

## 6. Mesure 5 — ce que Windows écrit en clair sur le disque

C'est la mesure principale (§ 12). Elle part de l'instantané `T0`, avant toute
autre manipulation de fichiers de test.

### 6.1 Règles

- `davprobe` sans `-dir` (mémoire).
- Ne jamais copier un fichier de test vers le disque local, ne pas taper le
  marqueur entier dans une commande (historique PowerShell :
  `%APPDATA%\Microsoft\Windows\PowerShell\PSReadLine\ConsoleHost_history.txt`).
- Deux marqueurs, recherchés séparément, en ASCII **et** en UTF-16LE (le registre,
  les `.lnk`, les bases de l'Explorateur stockent les noms en UTF-16) :
  - contenu : `'DAVPROBE' + '-CANARY'` (fichiers seedés) ;
  - nom : `'DAVPROBE' + '-NOM'`, porté par les noms des fichiers créés à la main
    (§ 6.3). Les noms des fichiers seedés (`10MB.bin`, `e000001.txt`) sont trop
    banals pour être recherchés.
- Le préfixe commun `DAVPROBE-` (avec le tiret) ne correspond pas au fichier
  Prefetch de l'outil lui-même (`DAVPROBE.EXE-xxxxxxxx.pf`).

### 6.2 Script de recherche (fichiers lisibles)

À enregistrer dans `C:\davprobe\Find-Marker.ps1`. Le motif est construit en
morceaux ; le script lit chaque fichier par blocs de 4 Mio (avec recouvrement) et
signale les correspondances ASCII et UTF-16LE.

```powershell
param(
    [string[]]$Root = @("$env:USERPROFILE", "$env:SystemRoot\ServiceProfiles",
                        "$env:SystemRoot\Temp", "$env:SystemRoot\CSC",
                        "$env:SystemRoot\Prefetch", "$env:ProgramData"),
    [string]$Suffix = '-CANARY'   # ou '-NOM'
)
$text   = 'DAVPROBE' + $Suffix
$latin1 = [Text.Encoding]::GetEncoding(28591)
$ascii  = $text
$utf16  = $latin1.GetString([Text.Encoding]::Unicode.GetBytes($text))
$buf    = New-Object byte[] (4MB)
foreach ($r in $Root) {
    Get-ChildItem -LiteralPath $r -Recurse -File -Force -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -notlike 'C:\davprobe\*' } |
    ForEach-Object {
        $file = $_
        try {
            $s = [IO.File]::Open($file.FullName, 'Open', 'Read', 'ReadWrite, Delete')
        } catch { Write-Warning "illisible : $($file.FullName)"; return }
        try {
            $tail = ''
            while (($n = $s.Read($buf, 0, $buf.Length)) -gt 0) {
                $chunk = $tail + $latin1.GetString($buf, 0, $n)
                foreach ($kind in 'ascii', 'utf16') {
                    $pat = if ($kind -eq 'ascii') { $ascii } else { $utf16 }
                    if ($chunk.Contains($pat)) {
                        [pscustomobject]@{ Kind = $kind; Path = $file.FullName;
                            Size = $file.Length; LastWrite = $file.LastWriteTime }
                    }
                }
                $tail = $chunk.Substring([Math]::Max(0, $chunk.Length - 2 * $utf16.Length))
            }
        } finally { $s.Dispose() }
    } | Sort-Object Path, Kind -Unique
}
```

Usage : `.\Find-Marker.ps1 -Suffix '-CANARY' | Format-Table -AutoSize`, puis avec
`-Suffix '-NOM'`. En utilisateur standard, il ne lit que ce que l'utilisateur peut
lire ; en admin (inspection), ajouter `-Root C:\` pour un balayage complet (long).
Les fichiers verrouillés par le système (`pagefile.sys`, `hiberfil.sys`,
`swapfile.sys`, ruches du registre en cours d'usage) sont illisibles en marche : ils
sont couverts par la recherche hors ligne (§ 6.4).

### 6.3 Déroulé

Mappage avec la meilleure configuration de la mesure 2. Avant l'étape B, refaire la
recherche (§ 6.2) : **référence, attendu 0 résultat**.

| Étape | Action (utilisateur standard) |
|---|---|
| B | Lire sans ouvrir d'application : `Get-FileHash R:\seed\10MB.bin` et `R:\seed\49MB.bin` |
| C | Ouvrir dans le Bloc-notes un petit fichier seedé (`R:\entries-…\e000001.txt` avec `-seed-entries 10`), le fermer sans enregistrer |
| D | Créer dans le Bloc-notes `R:\` + `DAVPROBE` + `-NOM-001.txt` (nom tapé au clavier, d'un seul tenant), y taper le marqueur de contenu suivi de `-NOTEPAD`, enregistrer, fermer |
| E | Prévisualiser `R:\seed\10MB.bin` et le fichier de D dans l'Explorateur (volet de visualisation activé), parcourir `R:\` et `R:\seed` |
| F | Écrire depuis PowerShell, sans marqueur dans la commande : `Set-Content -Path ('R:\' + 'DAVPROBE' + '-NOM-002.txt') -Value ('DAVPROBE' + '-CANARY-PS')` |
| O | Optionnel, si Office est installé : ouvrir, modifier, enregistrer un `.docx` créé sur `R:\` dont le texte contient le marqueur (tapé), le fermer |

Points de contrôle : après chaque point, lancer la recherche `-CANARY` puis `-NOM`,
et relever chaque emplacement trouvé (chemin, taille, date de modification) :

1. **P1 — après B à F**, lecteur toujours monté, 2 minutes après la dernière
   fermeture ;
2. **P2 — après démontage** (`net use R: /delete`), puis arrêt de `davprobe` ;
3. **P3 — après fermeture de session** puis reconnexion de `testuser` ;
4. **P4 — après redémarrage** de la VM ;
5. **P5 — optionnel**, 24 h plus tard VM allumée, pour la durée de rétention.

Après P4 : instantané `T5`, puis recherche hors ligne (§ 6.4).

Emplacements à inspecter en priorité (tous **[à vérifier]**, liste non exhaustive) :

| Emplacement | Ce qui y est réputé |
|---|---|
| `%SystemRoot%\ServiceProfiles\LocalService\AppData\Local\Temp\TfsStore\` (`Tfs_DAV`) | Cache de fichiers du redirecteur WebDAV (contenu en clair des fichiers ouverts) ; lecture réservée à l'admin |
| `%SystemRoot%\ServiceProfiles\LocalService\AppData\Local\Microsoft\Windows\INetCache\` | Cache WinINet du compte du service WebClient |
| `%LOCALAPPDATA%\Microsoft\Windows\INetCache\` | Cache WinINet de l'utilisateur |
| `%SystemRoot%\CSC\` | Fichiers hors connexion (Offline Files) — réputé concerner SMB plutôt que WebDAV |
| `%LOCALAPPDATA%\Microsoft\Windows\Explorer\thumbcache_*.db` | Miniatures et aperçus |
| `%APPDATA%\Microsoft\Windows\Recent\` (`.lnk`, `AutomaticDestinations`) | Noms et chemins des fichiers ouverts |
| `NTUSER.DAT`, `UsrClass.dat` (ShellBags, MRU) | Noms de dossiers et fichiers |
| `%SystemRoot%\Prefetch\*.pf` | Chemins des fichiers touchés par chaque exécutable |
| `%LOCALAPPDATA%\Packages\Microsoft.WindowsNotepad_8wekyb3d8bbwe\LocalState\TabState\` | État des onglets du Bloc-notes de Windows 11, contenu compris |
| `%TEMP%`, `%LOCALAPPDATA%\Microsoft\Office\UnsavedFiles\`, fichiers `~$*` et `~WRL*.tmp` | Fichiers temporaires et de récupération d'Office |
| Index de recherche Windows (`%ProgramData%\Microsoft\Search\Data\`) | Réputé ne pas indexer les lecteurs réseau par défaut |
| `pagefile.sys`, `swapfile.sys`, `hiberfil.sys` | Mémoire paginée (hors ligne seulement) |

Pour un dossier comme `TfsStore`, relever aussi la liste des fichiers et leurs
dates (`Get-ChildItem -Recurse -Force | Select FullName, Length, LastWriteTime`) :
c'est ce qui renseigne « combien de temps ».

### 6.4 Recherche hors ligne sur l'image disque (hôte)

C'est la recherche exhaustive (espace libre, fichiers verrouillés, journal NTFS
compris). VM **arrêtée** (pas en veille prolongée), disque non chiffré (§ 1.2).
Commandes à adapter au format de l'hyperviseur (qcow2, vhdx, vmdk) ; travailler sur
une copie.

```bash
qemu-img convert -O raw win11.qcow2 /chemin/scratch/win11.raw
M1=DAVPROBE; M2=-CANARY     # puis M2=-NOM
grep -a -o -- "$M1$M2" /chemin/scratch/win11.raw | wc -l                      # ASCII
grep -a -o -P -- "$(printf '%s' "$M1$M2" | sed 's/./&\\x00/g')" /chemin/scratch/win11.raw | wc -l  # UTF-16LE
grep -a -b -o -- "$M1$M2:[^:]*:[0-9]*" /chemin/scratch/win11.raw | sort -u | head -50
```

La dernière commande donne, pour le marqueur de contenu, le nom de fichier et le
numéro de bloc de chaque fragment : on sait ainsi quelle proportion d'un fichier a
fuité. Pour rattacher un décalage à un fichier, monter l'image en lecture seule
(`guestmount -a win11.raw -i --ro /mnt/win11`, ou `virt-ls`) et refaire un
`grep -rl -a` sur l'arborescence.

## 7. Résultats (à remplir)

Environnement : édition et build Windows `…`, hyperviseur `…`, chiffrement du
disque d'origine `…`, date `…`, opérateur `…`, commit de `retyc-desktop` `…`.

Paramètres WebClient lus (§ 3) :

| Valeur | Lue |
|---|---|
| `BasicAuthLevel` | |
| `FileSizeLimitInBytes` | |
| `FileAttributesLimitInBytes` | |
| `SendReceiveTimeoutInSec` | |
| Autres | |

Mesures 1 à 4 :

| # | Mesure | Commande / action | Réputé | Résultat `127.0.0.1` | Résultat `localhost` | Remarques |
|---|---|---|---|---|---|---|
| 1.1 | Service présent, type de démarrage | `sc qc webclient` | présent, manuel avec déclencheur | | — | |
| 1.2 | `sc start` sans admin | `sc.exe start webclient` | refusé | | — | |
| 1.3 | `net use` démarre le service | § 2 étape 2 | oui | | | |
| 1.4 | Interface « Connecter un lecteur réseau » | § 2 étape 3 | oui | | | |
| 2.1 | Basic sur HTTP (A1–A3) | `net use …` | refusé | | | `auth=` vu : |
| 2.2 | Sans authentification (A4) | `net use …` | accepté | | | |
| 2.3 | Basic sur HTTPS, certificat non importé (A5) | `net use https://…` | échec TLS | | | |
| 2.4 | Basic sur HTTPS, certificat importé (A6) | `net use https://…` | accepté | | | |
| 2.5 | Identifiant enregistré par Windows | `cmdkey /list` | non | | | |
| 3.1 | Lecture maximale (intègre) | § 4 | ≤ 50 000 000 o | | | |
| 3.2 | Écriture maximale | § 4 | ≤ 50 000 000 o | | | message d'erreur : |
| 4.1 | Premier accès | chrono | plusieurs s | | | WPAD : |
| 4.2 | Débit lecture | `Get-FileHash` 49 Mo | — | Mo/s | Mo/s | |
| 4.3 | Débit écriture | `Write-TestFile` 49 Mo | — | Mo/s | Mo/s | |
| 4.4 | Relecture servie par un cache | `davprobe.log` | — | | | |
| 4.5 | Listage 1000 / 2000 / 5000 / 10000 entrées | `Get-ChildItem` | plafond `FileAttributesLimitInBytes` | | | `resplen=` : |

Mesure 5 (une ligne par emplacement trouvé ; `C` = marqueur de contenu, `N` = marqueur
de nom, `a`/`u` = ASCII / UTF-16) :

| Emplacement | Étape source (B–F, O) | P1 monté | P2 démonté | P3 session | P4 redémarrage | P5 24 h | Taille, dates, remarques |
|---|---|---|---|---|---|---|---|
| | | | | | | | |

Recherche hors ligne (§ 6.4) après P4 :

| Marqueur | Occurrences ASCII | Occurrences UTF-16 | Fichiers / blocs identifiés |
|---|---|---|---|
| contenu | | | |
| nom | | | |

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
