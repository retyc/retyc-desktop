# Retyc Desktop — client graphique — conception

Date : 2026-11-20. Statut : à valider. Ce document est destiné à l'agent qui créera le
nouveau projet ; il ne suppose aucune connaissance de la conversation qui l'a produit.

Légende : **[décidé]** = tranché par le porteur du projet ; **[proposé]** = choix du
rédacteur, non contredit, modifiable ; **[à vérifier]** = fait non contrôlé, à mesurer
avant de s'appuyer dessus.

## 1. Intention

La CLI `retyc` (dépôt `github.com/retyc/retyc-cli`, Go) n'est pas utilisable par des
profils non techniques, surtout sous Windows. On veut un client graphique qui :

- monte automatiquement le stockage (les datarooms) dans l'explorateur de fichiers ;
- permet d'envoyer des fichiers depuis le menu contextuel ;
- ne demande aucune ligne de commande, aucun fichier de configuration.

Cibles **[décidé]** : Windows, macOS et Linux ; toutes tailles d'entreprise (postes
gérés par une DSI comme postes personnels). L'installation demande des droits
administrateur **[décidé, 2026-11-20]** : le pilote de système de fichiers (WinFsp sous
Windows) ne s'installe pas sans eux ; un installeur par machine qui l'embarque est
acceptable (voir § 8.5).
Critère directeur **[décidé]** : « il faut un truc simple ».

## 2. Objectifs, non-objectifs, anti-objectifs

Objectifs :

- Installer, se connecter, saisir sa passphrase une fois, et voir ses datarooms dans un
  lecteur. Aux démarrages suivants : rien à faire.
- Un seul cœur métier, celui de `retyc-cli` : aucune réimplémentation du chiffrement,
  de l'API ni de l'arborescence.
- Le secret de l'utilisateur stocké « de manière hyper sécurisée » **[décidé]**, et le
  changement de passphrase ou de clé pris en charge **[décidé]**.

Non-objectifs :

- Synchronisation hors-ligne, fichiers à la demande à la OneDrive (approche B) : pas
  dans les premiers lots, mais visée à terme **[décidé]** (voir § 4).
- Création de compte, création ou rotation de clé, gestion des membres, commandes
  d'administration, comptes machine : cela reste dans l'application web et la CLI
  **[proposé]**.
- SDK public stable pour des tiers (voir § 5).

Anti-objectifs (échec même si « ça marche ») :

- La passphrase écrite sur disque, dans un journal ou dans un rapport d'erreur.
- Des noms de fichiers ou de datarooms dans les journaux de l'agent. (Du contenu
  déchiffré sur le disque du poste n'est pas un anti-objectif : le poste appartient à
  l'utilisateur, et la synchronisation visée à terme l'impose ; voir § 12.)
- Un utilisateur qui doit ouvrir un terminal, éditer un fichier ou modifier le registre.
- Un serveur local (s'il en existe un)
  accessible sans authentification par un autre compte de la machine.

## 3. Ce qui existe dans `retyc-cli` (constaté le 2026-11-20)

- `internal/vfs` : service d'arborescence commun à WebDAV et FUSE, adressé par ID de
  dataroom et chemin absolu. Sans dépendance à `net/http`, cobra, viper, `config` ; ses
  réglages arrivent par `vfs.Options`, il n'écrit jamais sur stderr (`Options.Logf`).
  C'est la pièce directement réutilisable.
- `internal/retycfs` : pilote FUSE, **Linux uniquement** (go-fuse v2).
- `cmd/webdav*.go` : l'adaptateur WebDAV (handler, verrous, COPY, limitation de débit)
  vit **dans le paquet `cmd`**, à côté de cobra. `cmd/serve_common.go` porte la
  surveillance de l'authentification (`authWatch`) des serveurs longue durée.
- `internal/service`, `internal/api`, `internal/auth` : importent `internal/config` et
  écrivent des avertissements sur `os.Stderr` (une dizaine de sites chacun).
- `internal/keyring` : cache de l'identité déchiffrée dans le keyring de session Linux,
  avec TTL ; simple bouchon sur les autres OS.
- Identité : `service.ResolveUserIdentity` (`internal/service/auth.go`) déchiffre
  `UserKey.PrivateKeyEnc` (scrypt, ~256 Mio de mémoire) avec la passphrase, et met en
  cache **l'identité déchiffrée, jamais la passphrase**. `cachedUserIdentity` rejette
  une identité dont le destinataire n'est pas `UserKey.PublicKey`.
  `api.UserKey` = `{ID, UserID, PublicKey, PrivateKeyEnc, CreatedAt}`, lue par
  `GET /user/me/key/active`.
- Connexion : flux OIDC « device » (`internal/auth`), jeton dans
  `<configDir>/token.json` (0600), `auth.GetValidToken` comme point d'entrée unique.
- Chiffrement : AGE post-quantique seulement (MLKEM768-X25519).
- Aucun cgo dans le dépôt.
- Valeurs par défaut de build : sans `-tags prod`, l'API par défaut est celle de
  **développement** et le dossier de configuration est `.retyc/` dans le répertoire
  courant (`paths_dev.go` / `paths_prod.go`).
- **[à vérifier]** : que le module compile pour `GOOS=windows` et `GOOS=darwin`.

## 4. Approches

Façon de présenter les fichiers à l'utilisateur :

| | Approche | Pour | Contre |
|---|---|---|---|
| **A** | **Lecteur virtuel** (modèle Cryptomator) : un agent monte les datarooms via un adaptateur par OS au-dessus de `vfs` | Réutilise `vfs`, presque tout en Go | En ligne uniquement ; pilote à installer (droits admin sous Windows) |
| B | Synchronisation native (Cloud Files API, File Provider) | Meilleure expérience, hors-ligne, sans pilote | Trois bases de code natives, moteur de synchro et conflits à écrire |
| C | Pas de montage : fenêtre + glisser-déposer + menu contextuel | Identique partout | Ne répond pas à « monter le stockage » |

**A est retenue [décidé]** pour les premiers lots. **B est visée à terme [décidé]**, OS par
OS, derrière le même agent.

Façon d'obtenir le cœur métier :

| Approche | Verdict |
|---|---|
| Piloter le binaire CLI en sous-processus (`--json`) | Écartée : supervision de processus, progression sur stderr, passphrase à faire transiter |
| Second binaire dans le dépôt `retyc-cli` | Écartée : mêle à la CI de la CLI les runners Windows/macOS, la signature et les installeurs, avec un rythme de release différent |
| **Nouveau dépôt qui importe le cœur de `retyc-cli`, rendu importable** | **Retenue [décidé : nouveau projet ; proposé : import du module `retyc-cli`]** |
| Dépôt SDK séparé | Non retenue maintenant, **non écartée** : c'est l'étape suivante si un consommateur tiers apparaît ou quand l'API du cœur est stable |

## 5. Architecture

```
┌───────────────────────── poste de l'utilisateur ─────────────────────────┐
│  Coquilles natives fines            Agent Retyc Desktop (un processus Go) │
│  ───────────────────────            ──────────────────────────────────── │
│  icône de notification  ──┐         UI (icône, fenêtres)                  │
│  menu contextuel (lot 3) ─┼─ IPC ─▶ état : session, identité, montage     │
│  lancement à l'ouverture ─┘         coffre de l'OS (identité + jeton)     │
│                                     adaptateur de montage ──▶ vfs         │
│                                                              │            │
└──────────────────────────────────────────────────────────────┼────────────┘
                                                               ▼
                                              cœur importé de retyc-cli
                                              (service, vfs, api, auth, crypto)
                                                               │ HTTPS
                                                               ▼
                                                           API Retyc
```

- **Un agent par session utilisateur**, lancé à l'ouverture de session, une seule
  instance. Il porte tout l'état ; les coquilles natives ne contiennent pas de logique.
- **Adaptateur de montage** : une interface interne (monter, démonter, état) avec une
  implémentation par mécanisme. Ordre de préférence par OS **[décidé]** :

  | OS | Principal | Repli |
  |---|---|---|
  | Windows | WinFsp, embarqué dans l'installeur (droits admin) | Aucun : WebDAV abandonné comme montage **[décidé, 2026-11-20]** |
  | macOS | Aucun : pas de lecteur **[décidé, 2026-12-31]** (§ 15) | — |
  | Linux | Aucun : pas de lecteur **[décidé, 2026-12-31]** (§ 16) | — |

  Windows **[décidé, 2026-11-20]** : pas de repli pour un poste sans droits admin ;
  les mesures du WebDAV natif de Windows ont montré une lecture plafonnée à
  50 000 000 d'octets sans modification admin du registre, l'authentification Basic
  refusée en HTTP clair (HTTPS local et certificat dans le magasin utilisateur
  requis) et un service WebClient vieillissant (§ 8.4).
- **Adaptateur WinFsp [proposé]** : `github.com/winfsp/cgofuse` (API de type FUSE à
  chemins au-dessus de WinFsp ; se compile sans cgo sous Windows ; licence MIT), posé
  sur `vfs`. Il s'inspire de la façon dont `pkg/dav` projette les chemins sur `vfs`
  (un dossier par dataroom) et suit les règles de `retycfs` : pas de cache de
  données, écritures par `vfs.Spool`, table d'erreurs unique. Linux et macOS n'ont pas
  de lecteur (§ 15 et § 16).

- **Un seul lecteur, un dossier par dataroom [proposé]** (c'est ce qu'expose déjà
  l'adaptateur WebDAV de la CLI).
- Technologie d'interface **[proposé, laissé au constructeur]** : Go, un seul binaire,
  icône de notification + petites fenêtres ; Wails est le candidat, à valider par un
  essai sur les trois OS. Contrainte : pas de runtime à installer séparément par
  l'utilisateur.
- Langues de l'interface **[décidé, 2026-12-31]** : français quand la première langue
  préférée de l'OS est le français (langue d'affichage de Windows, langues préférées de
  macOS), anglais sinon. Elle est lue une fois, au démarrage ; aucun réglage ne la choisit.
  Les noms écrits sur le disque sont en anglais dans les deux cas.

## 6. Découpage en lots

Chaque lot est livrable seul et fera l'objet de sa propre spec détaillée, sauf les
lots 0 et 1, détaillés ici.

| Lot | Contenu |
|---|---|
| 0 | Prérequis dans `retyc-cli` : cœur importable |
| 1 | Socle sous Windows : agent, connexion, coffre, lecteur via WinFsp (cgofuse), installeur par machine signé embarquant WinFsp **[décidé, 2026-11-20]** |
| 2 | *Fusionné dans le lot 1* (ancien « adaptateur WinFsp ») ; numéro conservé pour ne pas décaler les références des lots suivants |
| 3 | Menu contextuel et transferts (§ 14) ; prioritaire sur le lecteur **[décidé, 2026-12-30]** |
| 4 | macOS : transferts seulement, sans lecteur **[décidé, 2026-12-31]** (§ 15) |
| 5 | Linux : transferts seulement, sans lecteur **[décidé, 2026-12-31]** (§ 16) |

Le lot 1 écrit donc l'adaptateur WinFsp en même temps que le reste de la chaîne
(dépôt, import du cœur, agent, coffre, installeur) : WebDAV n'est plus un moyen de
la valider d'abord, puisqu'il est abandonné sous Windows (§ 8.4). Windows d'abord :
c'est là que la CLI pose le plus de problèmes.

## 7. Lot 0 — rendre le cœur de `retyc-cli` importable

**État au 2026-11-20 : réalisé et fusionné sur `master`** de `retyc-cli` (commit
`b077a3bf73323a5e064b588c18bc01ce8656e6a0`, PR #104). Depuis, le
cœur est un module à part, `github.com/retyc/retyc-cli/core`, étiqueté avec la CLI : le
client épingle la version `v1.7.5`.
`internal/` est devenu `pkg/`, puis `core/` (sauf `pkg/dav`) ; la section « Core module
(`core/`) » du `CLAUDE.md` de `retyc-cli` décrit les règles et les points d'entrée (`pkg/dav`, `core/diag`,
`auth.SetTokenStore`, `service.SetIdentityCache`, `auth.Watch`) : c'est la référence
à lire avant le lot 1. Les tests n'ont pas été exécutés sous Windows ni macOS (code
compilé et vérifié par `go vet` seulement).

Ce que l'agent graphique doit savoir en plus, pour le lot 1 :

- **Ne pas appeler `config.SetEnvLogin(true)`.** Désactivé par défaut, cet
  interrupteur fait ignorer `RETYC_TOKEN` et les variables de compte machine : un
  poste dont l'environnement les définit ne doit pas changer l'identité de l'agent.
  Seule la CLI l'active.
- **Coffre indisponible ≠ déconnecté.** Quand le magasin de jeton échoue (coffre de
  l'OS verrouillé, erreur de lecture), `auth.GetValidToken` renvoie une erreur qui
  est à la fois `auth.ErrNoToken` et `auth.ErrTokenStore`, avec la cause. L'agent
  teste `ErrTokenStore` **avant** `ErrNoToken` : dans ce cas il passe en état
  « Erreur » (§ 8.2) et n'efface rien, au lieu de repasser en « Déconnecté ».
- **`service.LoginStart` traite un magasin en échec comme « pas de jeton »** et
  lance une nouvelle connexion. L'agent vérifie donc son coffre lui-même avant de
  l'appeler.
- **`diag.SetOutput`** : à appeler au démarrage, vers une destination que l'agent
  filtre (§ 8.3, noms de fichiers) ; les écritures y sont sérialisées.

À faire dans `retyc-cli`, par des changements sans effet sur le comportement de la CLI.
Exigences (le « comment » est laissé au constructeur) :

1. Les paquets nécessaires à l'agent (`service`, `vfs` et ses sous-paquets, `api`,
   `auth`, `crypto`, et ce qu'ils tirent) sont importables depuis un autre module. Pas
   de promesse de stabilité : le module reste en v0, le client épingle une version.
2. L'adaptateur WebDAV sort de `cmd` vers un paquet importable, sans cobra ni viper,
   avec la surveillance d'authentification dont il a besoin. Les tests existants
   (`newWebdavHandler`) continuent de passer.
3. Le cœur est utilisable **sans état global implicite** : pas de dépendance au
   répertoire courant, pas de défaut « développement » subi par un importateur (URL de
   l'API et dossier de configuration fournis explicitement par l'appelant).
4. Le cache d'identité et le stockage du jeton deviennent **injectables** : l'agent
   fournit son coffre, la CLI garde le keyring Linux et `token.json`.
5. Le cœur n'écrit plus directement sur `os.Stderr` quand il est utilisé en
   bibliothèque : les avertissements passent par un point d'injection (comme
   `vfs.Options.Logf`).
6. Le module compile et ses tests passent pour `windows/amd64`, `windows/arm64`,
   `darwin/arm64`, `darwin/amd64`, sans cgo.
7. Les règles de `CLAUDE.md` de `retyc-cli` restent vraies (règle de dépendance de
   `vfs`, erreurs enveloppées avec `%w`, codes de sortie, règle de confidentialité des
   traces) et le fichier est mis à jour.

## 8. Lot 1 — socle sous Windows

### 8.1 Parcours

```
1. Installation : un installeur signé (droits admin) ; une icône Retyc apparaît près de l'horloge.
2. Premier lancement : fenêtre « Se connecter » → le navigateur s'ouvre →
   l'utilisateur s'identifie → retour automatique à l'application.
3. « Saisissez la passphrase de votre clé » (une seule fois sur ce poste).
4. Un lecteur « Retyc » apparaît dans l'Explorateur : un dossier par dataroom.
5. Démarrages suivants : l'agent se lance avec la session, le lecteur est là,
   sans rien demander.

Menu de l'icône : Ouvrir le lecteur · État · Réglages · Se déconnecter · Quitter
```

Fenêtre d'état **[décidé, 2026-11-23]** : une fois le lecteur monté, la fenêtre montre
l'état (« Lecteur monté sur R: », compte connecté) et les actions de tous les jours ; la
fermer la masque, l'agent reste dans la zone de notification. Disposition **[décidé,
2026-12-31]** : Réglages est un engrenage en haut à gauche ; Se déconnecter et Quitter
sont en bas, en texte discret ; sans le lecteur, les transferts reçus et envoyés sont
derrière « Mes transferts ». Quitter demande toujours confirmation, menu de l'icône
compris. Elle s'ouvre au lancement par l'utilisateur, à un second
lancement et au clic sur l'icône ; seul le lancement à l'ouverture de session
(`--autostart` dans la valeur Run) reste silencieux. Sous Windows 11, l'icône est
rendue visible près de l'horloge au premier lancement (`IsPromoted` sous
`HKCU\Control Panel\NotifyIconSettings`), sauf si l'utilisateur a déjà choisi.
L'icône est celle de la charte (`brand-assets/Icon`) et porte une pastille d'état : verte
(lecteur monté), orange (action attendue ou en cours), rouge (déconnecté) ; grisée avec
pastille orange hors ligne, rouge en erreur.

Mémoire de la fenêtre **[décidé, 2026-12-31]** : son WebView2 pèse plusieurs fois l'agent.
La fenêtre n'est donc créée qu'à sa première ouverture, et détruite après 5 minutes
masquée ; la réouverture en crée une autre. Elle reste chargée tant qu'un transfert est
en préparation ou en cours d'envoi : ce qui est saisi n'existe que dans la page.

Hypothèse **[proposé]** : le compte et la clé existent déjà (créés dans l'application
web). Sans clé active, l'agent l'explique et renvoie vers l'application web.

Connexion **[proposé]** : le flux OIDC « device » existant, avec le client OIDC de la
CLI, sans nouveau client côté fournisseur d'identité. L'agent ouvre le navigateur sur
l'URL de vérification complète et interroge le fournisseur jusqu'à validation : c'est
ce qui produit le « retour automatique », sans redirection locale. La distinction
entre refus permanent et échec passager du rafraîchissement est celle du cœur
(`auth.IsPermanent`, `auth.RefreshError`).

### 8.2 États de l'agent

| État | Ce que voit l'utilisateur | Sortie |
|---|---|---|
| Déconnecté | Fenêtre « Se connecter » | Connexion réussie → Verrouillé |
| Verrouillé | Demande de passphrase | Passphrase correcte → Monté |
| Monté | Lecteur présent, icône normale | — |
| Hors ligne | Lecteur présent, icône grisée, opérations en échec propre | Retour du réseau → Monté |
| Erreur | Message compréhensible + action proposée | Selon le cas |

Une passphrase fausse laisse l'agent en « Verrouillé » avec un message clair
(`service.ErrWrongKeyPassphrase`) ; pas de verrouillage de compte côté agent.

### 8.3 Secrets **[décidé dans son principe, § 2]**

- **La passphrase n'est jamais stockée.** Elle sert une fois à déchiffrer
  `PrivateKeyEnc`, puis sa mémoire est libérée.
- L'agent conserve **l'identité AGE déchiffrée**, protégée par le coffre de l'OS, ainsi
  que le jeton de connexion (jamais de `token.json` en clair pour l'agent).

  | OS | Coffre | Lot |
  |---|---|---|
  | Windows | Clé RSA non exportable du TPM (Platform Crypto Provider) qui enveloppe une clé AES-256-GCM par secret, le tout scellé par DPAPI (portée utilisateur) ; DPAPI seul sans TPM utilisable, jamais pour un coffre déjà sous TPM | 1 |
  | macOS | Trousseau, accès réservé à l'application signée (§ 15.2) | 4 |
  | Linux | Secret Service (GNOME Keyring, KWallet) | 5 |

- À côté de l'identité, l'agent garde l'ID de la clé, sa clé publique et **l'empreinte
  (SHA-256) de `PrivateKeyEnc`** tel que servi par l'API.
- Contrôle au démarrage, puis toutes les 5 minutes **[proposé]**, et sur toute erreur
  de déchiffrement ou d'authentification, par `GET /user/me/key/active` :

  | Constat | Réaction |
  |---|---|
  | Empreinte de `PrivateKeyEnc` différente, même clé publique (passphrase changée) | Effacer l'identité, démonter, repasser en « Verrouillé » |
  | Clé publique différente (clé remplacée) | Idem |
  | Jeton de rafraîchissement refusé de façon permanente (compte désactivé, session révoquée) | Effacer identité et jeton, démonter, repasser en « Déconnecté » |
  | API injoignable | Ne rien effacer ; état « Hors ligne » |

  Dans le premier cas l'ancienne identité fonctionnerait encore techniquement ; on la
  redemande quand même, parce que c'est ce qu'attend quelqu'un qui change sa passphrase.
- « Se déconnecter » révoque le jeton côté serveur (`auth.Revoke`), efface identité et
  jeton, démonte. La clé du coffre (TPM, Trousseau) est supprimée aussi : une copie
  antérieure des fichiers ne s'ouvre plus. Si la révocation échoue (hors ligne), la
  déconnexion locale a tout de même lieu et l'utilisateur est averti que la connexion
  peut rester valide côté serveur jusqu'à son expiration : l'application web ne permet
  pas de la fermer **[décidé, 2026-12-31]**.
- Le jeton est lié à l'origine de l'API et au fournisseur d'identité : si l'un des deux
  change, il est effacé sans être envoyé et l'utilisateur se reconnecte. Un jeton d'une
  version antérieure n'est accepté que pour l'API de production. Le fournisseur
  d'identité n'est appelé qu'en https (http sur la machine locale seulement),
  redirections comprises.
- TPM effacé ou remplacé : les secrets sont perdus, l'utilisateur se reconnecte. TPM
  momentanément en panne : rien n'est effacé.
- Déverrouillage **[décidé]** : silencieux par défaut (le lecteur est là au démarrage) ;
  en option dans les réglages, déverrouillage par Windows Hello à chaque ouverture de
  session. Phasage **[proposé]** : le lot 1 livre le mode silencieux seulement ;
  l'option Windows Hello est un incrément séparé, hors critères d'acceptation du
  lot 1. Le coffre est conçu dès le départ pour accueillir les deux modes (changer de
  mode = ré-envelopper l'identité, sans redemander la passphrase).
- Rien de secret dans les journaux : ni passphrase, ni identité, ni jeton, ni nom de
  fichier ou de dataroom (même règle de confidentialité que les traces de `retyc-cli`).
  Attention : la sortie de diagnostic du cœur (`pkg/diag`) et le `Logf` par défaut de
  `pkg/dav` contiennent des noms de fichiers (erreurs de téléchargement, nœuds
  ignorés, verrous, progression des envois). L'agent fournit donc son propre
  `vfs.Options.Logf` et ne recopie jamais la sortie `diag` telle quelle dans ses
  journaux : il la jette ou la filtre.
- Limite assumée : aucun coffre ne protège d'un logiciel malveillant exécuté dans la
  session de l'utilisateur pendant que le lecteur est monté. Le modèle protège contre
  le vol du poste, la copie du disque, les sauvegardes et les autres comptes.
- Limites assumées après l'audit du 2026-12-31 :
  - **Serveur compromis, contenu.** Un transfert ou une dataroom n'est pas signé par son
    auteur, et les morceaux d'un fichier ne sont pas liés entre eux : un serveur
    compromis peut ajouter, tronquer ou réordonner du contenu, ou mentir sur
    l'expéditeur. L'agent vérifie seulement que les fichiers téléchargés sont ceux de la
    liste affichée (nom et taille). Un manifeste signé relève du cœur.
  - **Serveur compromis, clés.** Les clés publiques des destinataires viennent du
    serveur, sans vérification : un serveur compromis peut y ajouter la sienne et lire
    le transfert. Relève du cœur (empreintes, transparence des clés).
  - **Fenêtre.** Le moteur de Wails expose à la page plus que les fonctions de l'agent
    (presse-papiers, ouverture d'URL, dialogues), et Wails v3.2.0 ne permet pas
    d'annuler une navigation. La CSP stricte, sans script ni style extérieur, et
    l'absence de lien dans la page en tiennent lieu : ne pas les assouplir.

### 8.4 Montage (lot 1 : WinFsp) **[décidé, 2026-11-20]**

- L'agent monte les datarooms par l'adaptateur WinFsp (§ 5, cgofuse au-dessus de
  `vfs`) comme lecteur nommé « Retyc ». À l'arrêt ou à la déconnexion : démontage
  propre.
- Cycle de vie : montage une fois l'agent en état « Monté » (§ 8.2) ; démontage au
  passage en « Verrouillé », « Déconnecté » ou à la sortie de l'agent ; remontage
  au retour de l'état « Monté ». Un démontage refusé parce que des fichiers sont
  ouverts est signalé à l'utilisateur, jamais forcé en silence **[proposé]**.
- Lettre de lecteur : première libre en partant de `R:` **[proposé]**, mémorisée.
- **Pas de serveur local, donc pas de port ni de secret d'authentification à
  protéger** : la préoccupation « un autre compte joint `127.0.0.1` » disparaît. Elle
  devient : le lecteur n'est visible que dans la session de l'utilisateur qui l'a
  monté **[à vérifier]** pour WinFsp (montage fait par l'agent de la session ; à
  contrôler sur un poste multi-sessions, RDS compris).
- Contraintes de l'adaptateur **[proposé]** : un dossier par dataroom ; pas de cache
  de données ; écritures par `vfs.Spool` ; table d'erreurs unique (règles de
  `retycfs`).
- **Fichiers non envoyés [décidé, 2026-12-31]** : un fichier qui n'a pas pu être envoyé à
  sa fermeture ou au démontage est gardé en clair, sous son nom, dans
  `%LOCALAPPDATA%\Retyc\Unsent`, nom fixe quelle que soit la langue. Une notification,
  sans nom de fichier, prévient l'utilisateur ; la fenêtre propose d'ouvrir le dossier. Pas de nouvel essai
  automatique. Ni la déconnexion ni la désinstallation n'effacent ce dossier. Si la copie
  échoue, le fichier reste dans le dossier tampon, protégé de la purge ; le démarrage
  suivant le déplace, y compris depuis un dossier tampon que les réglages ne désignent
  plus, à condition que ce dossier appartienne à l'utilisateur. Un contenu qui n'a jamais
  été téléchargé n'est pas gardé : si seule la taille du fichier avait changé, la
  notification dit que rien n'a changé sur Retyc.
- Un fichier dont une écriture a échoué n'est jamais envoyé comme nouvelle version ; il
  est gardé avec la mention « (incomplete) ». Si l'écriture interrompue devait remplacer
  tout le fichier, seuls les octets écrits sont gardés.
- Les noms que Windows ne peut pas ouvrir (caractères de contrôle, `NUL`, `COM1`,
  `aux.txt`…) ne sont pas présentés sur le lecteur.
- Dans un dossier tampon choisi par l'utilisateur, l'agent n'écrit et ne purge que dans un
  sous-dossier à lui, fermé aux autres comptes. Un volume sans droits d'accès (FAT, exFAT)
  est refusé.
- **Disque local, risque assumé [décidé, 2026-12-31]** : Windows voit le lecteur comme un
  disque local. Les fichiers déposés par d'autres membres d'une dataroom n'ont pas de
  marque de provenance, et les programmes s'y lancent sans avertissement.
- Note historique (WebDAV abandonné sous Windows). Le montage par WebDAV local a été
  mesuré sur Windows 11 (`docs/measurements/2026-11-windows-webdav-results.md`) : lecture
  plafonnée à 50 000 000 d'octets sans modification admin du registre, Basic refusé
  sur `http://127.0.0.1` (HTTPS local et certificat dans le magasin utilisateur
  nécessaires), service WebClient vieillissant. Ces limites ont fait écarter WebDAV
  comme montage Windows ; le fichier de résultats reste la référence.
- **[à vérifier]** par le constructeur, sur Windows 10 et 11 : débit, comportement
  sur un dossier de quelques milliers d'entrées, fichiers de plus de 50 Mo en lecture
  et en écriture, ouverture et enregistrement depuis les applications bureautiques.

### 8.5 Installation et mise à jour

- Installeur Windows signé (le certificat de signature de code est à fournir par le
  porteur du projet). **Installation par machine, avec droits admin [décidé,
  2026-11-20]** : l'installeur embarque le MSI de WinFsp et l'installe (ou le met à
  jour) ; plus d'installation par utilisateur sans droits admin.
- **[à vérifier]** : que l'exception « logiciel libre » de la licence de WinFsp
  autorise la redistribution du MSI dans cet installeur (voir § 12).
- Lancement automatique à l'ouverture de session, désactivable dans les réglages.
- Mise à jour **[proposé]** : l'agent vérifie la présence d'une version plus récente
  et la signale ; la mise à jour automatique silencieuse n'est pas dans le lot 1.
- L'agent est construit avec une version (`cmd.Version` ou son équivalent après le
  lot 0) : l'API répond 426 à un client sous sa version minimale ; ce cas affiche
  « mise à jour requise ».
- Réglages **[décidé, 2026-11-21]** : un menu « Réglages… » de l'icône ouvre un écran
  qui reprend les réglages de la CLI utiles au client graphique (démarrage automatique,
  lettre de lecteur, lecture seule, concurrence et rejeu, cache, dossier tampon,
  fichiers locaux) ; l'URL de l'API (production par défaut) est dans une section
  « Avancé » et impose une reconnexion. Le fichier de configuration sous
  `%LOCALAPPDATA%\Retyc` reste la source, éditable aussi par une stratégie
  d'entreprise.

### 8.6 Critères d'acceptation du lot 1

1. Sur un Windows 11 vierge, un utilisateur non technique obtient son lecteur en
   suivant uniquement les écrans, l'installation (droits admin) étant faite une fois
   par un administrateur.
2. Après redémarrage du poste, le lecteur est présent sans saisie.
3. Ouvrir, modifier et enregistrer un document bureautique depuis le lecteur
   fonctionne ; copier un dossier vers le lecteur fonctionne.
4. Changer la passphrase dans l'application web fait redemander la passphrase à
   l'agent en moins de 5 minutes ; une rotation de clé aussi.
5. « Se déconnecter » ne laisse ni identité ni jeton dans le coffre, ni lecteur.
6. Aucun secret ni nom de fichier dans les journaux de l'agent (test automatisé).
7. Un autre compte Windows de la même machine ne voit pas le lecteur ni son contenu
   **[à vérifier]** pour WinFsp (§ 8.4).
8. Un fichier de plus de 50 Mo (par exemple 200 Mo) est lisible et inscriptible
   depuis le lecteur, contenu intact.

## 9. Lots suivants (cadrage, à spécifier séparément)

- **Lot 2 — fusionné dans le lot 1** **[décidé, 2026-11-20]** : l'adaptateur WinFsp
  (`cgofuse` au-dessus de `vfs`, § 5) est livré dans le lot 1 ; le pilote `retycfs`
  (go-fuse, Linux) sert de référence de comportement, pas de code à porter tel quel.
  Plus de choix automatique WinFsp / WebDAV : WinFsp est le seul montage Windows.
- **Lot 3 — menu contextuel et transferts** : parcours défini le 2026-12-30, voir § 14.
- **Lot 4 — macOS** : transferts seulement, défini le 2026-12-31, voir § 15.
- **Lot 5 — Linux** : transferts seulement, défini le 2026-12-31, voir § 16.

## 10. Contraintes

- Chiffrement de bout en bout inchangé : AGE post-quantique seulement, tout passe par
  le cœur de `retyc-cli`.
- HTTP/2 seulement, transport construit par `api.BaseTransport` ; respecter la
  limitation de débit (429 rejoué par le cœur).
- Vocabulaire : « transfert » côté utilisateur (le backend dit `share`) ; « clé
  d'organisation », jamais « master key ».
- Commentaires de code en anglais.

## 11. Laissé au constructeur

- Nom du dépôt et du binaire, structure des paquets du nouveau projet.
- Bibliothèque d'interface (Wails ou autre), mécanisme d'IPC, format de l'installeur.
- Mécanique exacte de Windows Hello.
- Forme précise des points d'injection du lot 0.
- Stratégie de tests (au minimum : tests unitaires de la machine à états et du
  contrôle de clé ; test de bout en bout sur une machine Windows).

## 12. Décisions issues de la relecture « constructeur » (2026-11-20)

- **Cache de Windows [décidé, corrigé le 2026-11-20].** Une version précédente de ce
  document attribuait à tort au porteur du projet l'interdiction d'un montage qui fait
  écrire Windows en clair sur le disque. Ce n'est pas le cas : le poste appartient à
  l'utilisateur, ce que Windows y met en cache (par exemple `TfsStore` du client
  WebDAV) est de son ressort, pas de celui de l'agent. Conséquences :
  - Ce que Windows met en cache n'est donc jamais un motif de refuser un montage
    (sans avertissement ni confirmation pour l'utilisateur).
  - Le WebDAV natif de Windows est malgré tout abandonné, pour d'autres raisons
    (plafond de lecture de 50 Mo, authentification, service vieillissant) : voir la
    décision « WebDAV abandonné sous Windows » ci-dessous et § 8.4.
  - Même logique pour la synchronisation visée à terme (approche B) : les fichiers
    déchiffrés sur le disque du poste sont attendus.
  - Reste interdit : secrets (passphrase, identité, jeton) en clair, et noms de
    fichiers ou de datarooms dans les journaux de l'agent (§ 8.3).
- **WebDAV abandonné sous Windows [décidé, 2026-11-20].** Les mesures
  (`docs/measurements/2026-11-windows-webdav-results.md`) montrent : lecture plafonnée
  à 50 000 000 d'octets sans changement admin du registre ; Basic refusé en HTTP clair
  (HTTPS local et certificat dans le magasin utilisateur nécessaires) ; service
  WebClient vieillissant. WinFsp devient le seul montage Windows, dès le lot 1 (le
  lot 2 est fusionné dans le 1), sans repli non-admin.
- **Installation avec droits admin [décidé, 2026-11-20].** Un installeur par machine
  qui embarque le MSI de WinFsp est acceptable (précédemment : installation par
  utilisateur sans droits admin).
- **Adaptateur WinFsp [proposé].** `github.com/winfsp/cgofuse` (MIT, sans cgo sous
  Windows) sur `vfs`, selon § 5 et § 8.4. Linux n'a pas de lecteur (§ 16.1).
- **Licence [décidé].** Le client graphique est ouvert, sous licence MIT, comme
  `retyc-cli`. **[à vérifier]** par le constructeur : que l'exception « logiciel
  libre » de WinFsp couvre bien un client MIT redistribuant WinFsp dans son
  installeur.
- **Version minimale côté API [décidé].** Le client graphique est un client distinct
  pour le backend, avec son propre minimum. Il s'annonce par son propre `User-Agent`
  (nom et version du client graphique, pas ceux de la CLI). Voir § 13.
- **Durée de la session [décidé].** Le jeton de rafraîchissement ordinaire vit une
  semaine, ce qui obligerait à tout ressaisir après des congés. Le client OIDC
  existant accepte le scope `offline_access` : **l'agent le demande à la connexion**
  (les scopes du flux « device » viennent de `config.OIDCConfig.Scopes`) et obtient
  un jeton hors-ligne. Aucun changement côté fournisseur d'identité. Les règles du
  § 8.3 restent inchangées : un refus permanent du rafraîchissement efface identité
  et jeton. **[à vérifier]** par le constructeur : la durée d'inactivité réellement
  accordée à un jeton hors-ligne par le fournisseur d'identité, pour l'indiquer dans
  la documentation utilisateur.
- **Diffusion [décidé].** Binaires publiés en releases GitHub publiques ; la
  vérification de mise à jour interroge ces releases. Signature dans la CI GitHub
  (et signature cosign du fichier de sommes, comme `retyc-cli`).

Question restante :

- **Certificat de signature de code Windows** : type (OV ou EV, jeton matériel ou
  signature cloud) et date de mise à disposition. Nécessaire avant la première
  diffusion, pas avant.

## 13. Prérequis hors des deux dépôts (backend)

À planifier par le porteur du projet ; le constructeur ne le réalise pas.

- Backend : reconnaître le client graphique par son `User-Agent` et lui appliquer un
  minimum de version propre (réponse 426 en dessous). Tant que ce n'est pas fait, le
  comportement de l'API face à un `User-Agent` inconnu est **[à vérifier]** avant le
  premier test de bout en bout.

## 14. Lot 3 — transferts depuis le gestionnaire de fichiers (2026-12-30)

Intention **[décidé]** : envoyer un transfert depuis le poste, sans passer par
l'application web. Cette section prévaut sur les précédentes en cas de contradiction.

### 14.1 Lecteur derrière un flag **[décidé]**

- Le montage (§ 8.4) est désactivé par défaut. `RETYC_DESKTOP_MOUNT=1` l'active, sous
  Windows uniquement. Son code reste tel quel : une vraie synchronisation (approche B)
  le remplacera à terme.
- Sans le flag, l'agent connecté est « Prêt » au lieu de « Monté », et l'interface
  masque ce qui ne concerne que le lecteur.
- La passphrase de la clé n'est pas demandée pour envoyer : `service.SendTransfer`
  n'utilise que la clé publique. Il faut une connexion et une clé active.
- L'installation par défaut se fait sans droits admin, WinFsp n'étant plus requis (ceci
  revient sur les décisions du 2026-11-20, § 1, § 8.5 et § 12).
- Installeur **[décidé, 2026-12-31]** : un MSI par utilisateur (`packaging/windows`,
  construit par wixl), x64 seulement, sans WinFsp. Il n'est pas signé tant que le
  certificat manque.
- Désinstallation **[décidé, 2026-12-31]** : elle révoque le jeton côté serveur (10 s au
  plus, sans bloquer hors ligne), puis efface le coffre, le spool, les données du
  WebView2, les journaux et l'état. Seuls restent `config.yaml`, sans secret, et les
  fichiers non envoyés (§ 8.4). Une mise à jour n'efface rien.

### 14.2 Parcours d'envoi **[décidé]**

1. Clic droit sur des fichiers ou des dossiers, « Envoyer avec Retyc » ; ou « Nouveau
   transfert… » dans le menu de l'icône.
2. Fenêtre : fichiers et taille totale (ajout par glisser-déposer), destinataires
   (facultatif, 5 au plus), objet, message, expiration (1 jour par défaut).
3. Progression, annulation ; la fenêtre peut être fermée, une notification prévient à
   la fin.
4. Résultat : copier le lien, copier la passphrase du transfert s'il y en a une. Elle est
   masquée tant que l'utilisateur ne demande pas à la voir **[décidé, 2027-01-01]**.

- Écran de préparation **[décidé, 2027-01-01]** (étude :
  `docs/studies/2027-01-creation-transfert.md`, option A) :
  - Un seul écran, sur le modèle d'un e-mail. Sans fichier, il ne montre que la zone de
    dépôt, ses deux boutons et « Annuler ». Avec des fichiers, ceux-ci tiennent sur une
    ligne qui se déplie ; les éléments laissés de côté restent toujours visibles.
  - « À » : chaque adresse devient une pastille, à la frappe (`,` `;` Entrée, Tab, espace
    après une adresse, sortie du champ) ou au collage, `Nom <adresse>` compris. Le nom
    collé est ignoré, sauf les adresses qu'il contient hors guillemets : elles ont leur
    pastille. Un nom sans guillemets a une virgule au plus (« Dupont, Jean ») ; les mots
    qui le précèdent deviennent des pastilles. Une adresse invalide reste, en rouge, et un clic la remet en
    édition. Un texte de plus de 16 Kio ou de 100 éléments est refusé en entier. Entrée
    dans ce champ n'envoie jamais. Les adresses sont lues en Go seulement.
  - Une adresse a un nom de domaine, et aucun caractère invisible.
  - La pastille d'un membre montre son nom, qu'il a choisi ; elle montre son adresse si ce
    nom contient « @ » ou si deux pastilles ont le même.
  - Membres de l'organisation (`GET /organization/members`, ouvert à tous ses membres) :
    5 suggestions au plus pendant la frappe, et un sélecteur, « Organisation… ». Seuls
    les comptes actifs de personnes, autres que l'utilisateur, sont proposés ; sans clé
    active, la mention « passphrase nécessaire ». Jusqu'à 100 membres, la liste est
    gardée en mémoire et filtrée sur le poste, sans tenir compte des accents ; au-delà,
    le serveur cherche. Elle est oubliée à la fin de la session.
  - Sans organisation, ou seul dans la sienne, l'utilisateur ne voit pas le bouton. Une
    panne de cette liste ne bloque ni la saisie d'adresses ni l'envoi.
  - Le bouton dit ce qu'il fait, « Créer le lien » ou « Envoyer à 2 personnes », et une
    phrase annonce la suite ; l'adresse en cours de frappe compte déjà. Si ce qui partirait
    n'est pas ce que le bouton annonçait au moment du clic, rien n'est envoyé : le bouton
    change, et l'utilisateur clique de nouveau. Il est inactif avec une adresse invalide
    ou plus de 5 destinataires.
  - Le « titre » de l'API s'appelle « objet » à l'écran, et « Sans objet » dans les
    listes.
  - Échap ferme les suggestions, ou arrête leur recherche, puis le sélecteur, puis la
    fenêtre.
- Passphrase du transfert, comme dans l'application web : générée s'il n'y a pas de
  destinataire, ou si l'API répond `PASSPHRASE_REQUIRED` (un destinataire sans clé).
- Taille et expiration maximales : `GET /user/capabilities/upload`.
- La v1 comprend la liste des transferts envoyés (copier le lien, désactiver). La
  réception vient ensuite : elle demande la passphrase de la clé.
- Les noms de fichiers et de membres, objets et adresses ne vont jamais dans les journaux (§ 8.3), y
  compris ceux que reçoit la seconde instance dans ses arguments.
- Sécurité de l'envoi et de la réception **[décidé, 2026-12-31]** :
  - Seul le fichier ordinaire ajouté par l'utilisateur part. S'il a été remplacé depuis
    (lien, autre fichier, réenregistrement), l'envoi est refusé et l'utilisateur doit
    l'ajouter de nouveau. Sous Windows, les fichiers ne peuvent être ni renommés ni
    supprimés pendant l'envoi.
  - Les fichiers téléchargés doivent être ceux de la liste affichée (nom et taille) ;
    toute différence arrête le téléchargement. Une liste de plus de 100 000 fichiers ou
    aux tailles incohérentes est refusée. L'espace libre est vérifié avant d'écrire.
  - La passphrase copiée par son bouton est exclue de l'historique du presse-papiers et
    de sa synchronisation, sauf sous Linux (§ 16.2) ; elle n'est pas effacée
    automatiquement.
  - L'objet d'un transfert n'est pas chiffré, l'écran le dit.
  - Sous Windows, un transfert reçu qui contient des fichiers que l'Explorateur
    interprète à l'affichage du dossier (raccourcis, `desktop.ini`…) est signalé avant
    son téléchargement, sans blocage.
  - Les messages des autres lancements sont bornés et vérifiés avant lecture ; les
    chemins réseau y sont acceptés, pour envoyer depuis un partage.

### 14.3 Par OS **[décidé]**

| OS | Point d'entrée | Statut |
|---|---|---|
| Windows | Verbe de registre par utilisateur (`HKCU`), sous « Afficher d'autres options » sous Windows 11 | Premier |
| Linux | Nautilus, Nemo, Caja, Dolphin ; « Ouvrir avec » ailleurs (§ 16.3) | Fait **[à vérifier]** dans les gestionnaires |
| macOS | Service du Finder (§ 15.3) | Fait **[décidé, 2026-12-31]** |

- Le code commun (envoi, états, page de la fenêtre) ne dépend d'aucun OS.
- Windows lance un processus par élément sélectionné : l'agent les regroupe dans une
  seule fenêtre.
- Premier niveau du menu de Windows 11 : extension signée, après le certificat (§ 12).
- Linux : voir § 16.
- macOS : développé sur une VM Intel ; voir § 15.

### 14.4 Dossiers **[décidé]**

L'arborescence est conservée comme dans l'application web : le chemin relatif est
chiffré dans `name_enc`. `SendTransfer` le permet depuis la v1.7.5 du cœur (ajout demandé
à `retyc-cli` le 2026-12-30) : fichiers et dossiers sont envoyés.

## 15. Lot 4 — macOS (2026-12-31)

Cette section prévaut sur les précédentes en cas de contradiction.

### 15.1 Périmètre **[décidé]**

- Transferts seulement : connexion, envoi, transferts envoyés et reçus, réglages, icône
  dans la barre des menus. Pas de lecteur : ni FUSE-T, ni WebDAV, ni extension noyau, ni
  droits admin. `RETYC_DESKTOP_MOUNT` y est sans effet.
- Le code commun de l'interface et du lancement est partagé avec Windows ; seul ce qui
  parle au système est écrit par OS.

### 15.2 Socle **[décidé]**

| Élément | Choix |
|---|---|
| Interface | Wails sans cgo (tag `purego`), qui compile depuis Linux ; vérifié sur la VM (macOS 14, Intel). Un clic gauche sur l'icône ouvre le menu : ouvert par un clic droit, il laisse la fenêtre sans clavier |
| Coffre | Clé AES aléatoire dans le Trousseau, qui scelle les fichiers du coffre existant. Un refus est retenu 5 minutes ; quitter n'attend pas la réponse à la question du système |
| Instance unique | LaunchServices, et un verrou de fichier pour les lancements directs |
| Démarrage automatique | Un `LaunchAgent` de l'utilisateur, qui demande l'application à `/usr/bin/open` avec `--autostart`. `SMAppService` est écarté : sans compte Apple Developer, macOS refuse de lancer l'application après une mise à jour (constaté). Contrepartie : les Réglages Système l'affichent sous le nom « open » |
| Fichiers reçus | Attribut `com.apple.quarantine` sur les fichiers et les dossiers créés, équivalent du marquage fait sous Windows |

### 15.3 Finder **[décidé]**

« Envoyer avec Retyc » est un Service déclaré par l'application (`NSServices`) : rien à
installer à part, et toute la sélection arrive en une fois, même quand l'agent ne tourne
pas. Il est au premier niveau du menu contextuel, actif d'office, et se désactive dans les
Réglages Système : le réglage équivalent de l'agent est masqué.

### 15.4 Diffusion **[décidé, 2026-12-31]**

- Application universelle (Intel et Apple Silicon) dans un `.dmg`, construite et essayée par
  la CI sur un runner macOS, puis publiée avec la release.
- Pas de compte Apple Developer pour l'instant : la signature est ad hoc. Gatekeeper bloque
  l'application téléchargée jusqu'à « Ouvrir quand même », et le Trousseau redemande l'accès
  à chaque mise à jour (constatés). La CI signe et notarise dès que les secrets du README
  sont renseignés.
- Limite de la signature ad hoc : rien ne distingue Retyc d'une autre application de même
  identifiant. LaunchServices peut la lancer à sa place à l'ouverture de session, si
  l'utilisateur l'a déjà ouverte une fois (constaté, 2026-12-31).
- Limite connue **[décidé, 2026-12-31]** : sur un volume exFAT ou FAT, macOS range les
  attributs de `note.txt` dans `._note.txt`. Un transfert qui contient les deux fichiers y
  perd le contenu du second, ou s'arrête.
- Mettre l'application à la corbeille ne lance aucun nettoyage ; « Se déconnecter » efface
  les secrets.
- La VM est en Intel : un essai sur un Mac Apple Silicon est requis avant de publier.

## 16. Lot 5 — Linux (2026-12-31)

Cette section prévaut sur les précédentes en cas de contradiction.

### 16.1 Périmètre **[décidé, 2026-12-31]**

- Transferts seulement, comme sous macOS (§ 15.1) : pas de lecteur, donc ni FUSE ni
  WebDAV. `RETYC_DESKTOP_MOUNT` y est sans effet.
- amd64 et arm64. Essayé sur les sessions GNOME (images live) d'Ubuntu 24.04 et de Fedora 45,
  seules distributions testées **[décidé, 2026-12-31]** ; les autres qui ont GTK 4.8 et
  WebKitGTK 6.0 (2.40) peuvent marcher, sans essai.

### 16.2 Socle **[décidé]**

| Élément | Choix |
|---|---|
| Interface | Wails sans cgo (tag `purego`, `CGO_ENABLED=0`) : GTK 4 et WebKitGTK 6.0 sont chargés à l'exécution. Le tag est obligatoire pour toutes les commandes Go sous Linux |
| Coffre | Clé AES aléatoire dans le Secret Service (GNOME Keyring, oo7, KWallet), qui scelle les fichiers du coffre. Jamais de secret en clair : sans Secret Service, rien n'est enregistré |
| Instance unique | Le nom `com.retyc.desktop.Agent` sur le bus de session fait foi, même quand deux lancements ne voient pas le même `XDG_RUNTIME_DIR` (terminal d'un snap). Un verrou de fichier, dans `/run/user/<uid>`, sert aussi sans bus. D-Bus passe la demande à l'agent lancé |
| Démarrage automatique | `~/.config/autostart/com.retyc.desktop.desktop` |
| Données | `~/.local/share/retyc-desktop` |
| Icône | StatusNotifierItem. GNOME n'en montre aucune sans l'extension AppIndicator (Ubuntu l'a) : la fenêtre permet alors tout. Les indicateurs Ayatana (MATE, Xfce) ne lisent que le nom d'une icône du thème, pas l'image que donne Wails : les paquets installent une icône par état, et l'agent publie son nom en lisant un champ privé de Wails, ce que contrôle `check-linux-package.sh` |
| Passphrase d'un transfert | Son bouton la copie sans la marque qui l'exclut de l'historique du presse-papiers (§ 14.2), que GTK 4 ne sait pas donner : l'écran le dit **[décidé, 2027-01-01]**. Sans bouton, l'utilisateur la copierait à la main, sans marque non plus |
| Isolation de la fenêtre | Ubuntu refuse les espaces de noms utilisateur aux programmes sans profil AppArmor, et le bac à sable de WebKitGTK en a besoin : le paquet installe un profil `unconfined` qui ne fait que les autoriser |

### 16.3 Gestionnaires de fichiers **[décidé]**

Les paquets installent « Envoyer avec Retyc » pour tous les utilisateurs, sur les fichiers et
les dossiers locaux, avec toute la sélection en un seul lancement de
`retyc-desktop --send` : le réglage de l'agent est donc masqué.

| Gestionnaire | Fichier |
|---|---|
| Nautilus (API 3.0 et 4.x), Caja | Extensions Python. Les liaisons Python sont recommandées par le paquet, pas exigées |
| Nemo | `.nemo_action` |
| Dolphin | Menu de service KIO |
| Autres | « Ouvrir avec », par une entrée masquée des menus d'applications |

- L'extension lance l'agent dans une portée systemd à part, pour qu'il survive au
  gestionnaire de fichiers (constaté avec Nautilus). Si `systemd-run` échoue, elle le lance
  directement, jamais deux fois : un octet écrit depuis la portée dit qu'elle est en place.
- Nautilus et Caja ne lisent leurs extensions qu'à leur démarrage, et Caja dure autant que la
  session : le paquet dit, à la première installation, de le relancer ou de se reconnecter.
  Tant que le gestionnaire lancé est plus ancien que l'installation, l'écran d'état propose de le
  redémarrer (`caja -q`, `nautilus -q`) **[décidé, 2027-01-01]**, jamais sans un clic : ses fenêtres
  se ferment. Après une suppression, l'extension encore en mémoire n'affiche plus l'entrée
  (constaté avec Caja 1.26 sous Ubuntu 26.04, en conteneur).
- « Ouvrir avec » ne déclare que des types courants, ni les dossiers ni
  `application/octet-stream`. Sur un système sans application pour l'un de ces types, le
  bureau peut choisir Retyc par défaut : il ouvre alors un transfert, sans rien envoyer.

### 16.4 Diffusion **[décidé, 2026-12-31]**

- Paquets `.deb` et `.rpm` construits par `nfpms` de goreleaser, publiés avec la release ;
  pas d'archive `tar.gz`. Ni signature GPG : la signature cosign des sommes fait foi.
- Les bibliothèques chargées à l'exécution sont déclarées à la main. Fedora n'a pas de nom
  virtuel pour le Secret Service : le `.rpm` recommande GNOME Keyring, KWallet ou oo7, et
  n'ajoute rien à côté d'oo7, celui de Fedora Workstation.
- À l'installation, pas à une mise à jour, le paquet démarre l'agent dans la session de celui qui
  installe (`SUDO_UID` ou `PKEXEC_UID`), par son `systemd --user`, si elle a un écran
  **[décidé, 2027-01-01]**. Après `apt remove`, dpkg présente une réinstallation comme une mise à
  jour : `preinstall.sh` fait la différence.
- Linux laisse tourner un programme dont le fichier est remplacé ou supprimé : l'agent surveille
  donc le sien **[décidé, 2027-01-01]**. Après une mise à jour, il reste à l'ancienne version, le
  dit et propose de redémarrer, jamais seul ni pendant un transfert, même en préparation. Après une suppression, il se
  ferme, une fois les transferts finis. La connexion reste sur le poste : la suppression ne
  touche à aucun dossier personnel, et on réinstalle parfois aussitôt.
- La CI installe, démarre et retire les paquets amd64 en conteneur, et contrôle le contenu
  des paquets arm64.
- `rpm -U` refuse un paquet sans signature sous Fedora 45 ; `dnf install` l'accepte pour un
  fichier local, avec un avertissement (constatés).
- Vérifié sur les deux sessions GNOME : installation, connexion, envoi, réception, coffre
  (GNOME Keyring et oo7), menu de Nautilus, profil AppArmor, mise à jour et suppression.
- **[à vérifier]** : KDE (Dolphin, KWallet), Nemo et l'exécution sur arm64.
