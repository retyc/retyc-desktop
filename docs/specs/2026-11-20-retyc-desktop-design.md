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
gérés par une DSI comme postes personnels, avec ou sans droits administrateur).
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
- Un serveur local accessible sans authentification par un autre compte de la machine.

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
| **A** | **Lecteur virtuel** (modèle Cryptomator) : un agent monte les datarooms via un adaptateur par OS au-dessus de `vfs` | Réutilise `vfs`, presque tout en Go, repli sans droits admin | En ligne uniquement ; repli WebDAV dégradé sous Windows |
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

  | OS | Principal | Repli sans droits admin |
  |---|---|---|
  | Windows | WinFsp, embarqué dans l'installeur | WebDAV local |
  | macOS | FUSE-T (sans extension noyau) | WebDAV local |
  | Linux | FUSE (pilote existant) | — |

- **Un seul lecteur, un dossier par dataroom [proposé]** (c'est ce qu'expose déjà
  l'adaptateur WebDAV de la CLI).
- Technologie d'interface **[proposé, laissé au constructeur]** : Go, un seul binaire,
  icône de notification + petites fenêtres ; Wails est le candidat, à valider par un
  essai sur les trois OS. Contrainte : pas de runtime à installer séparément par
  l'utilisateur.
- Langues de l'interface **[proposé]** : français et anglais, selon la langue de l'OS.

## 6. Découpage en lots

Chaque lot est livrable seul et fera l'objet de sa propre spec détaillée, sauf les
lots 0 et 1, détaillés ici.

| Lot | Contenu |
|---|---|
| 0 | Prérequis dans `retyc-cli` : cœur importable |
| 1 | Socle sous Windows : agent, connexion, coffre, lecteur via WebDAV local, installeur signé |
| 2 | Adaptateur WinFsp (WebDAV devient le repli) |
| 3 | Menu contextuel et transferts |
| 4 | macOS (FUSE-T, trousseau, notarisation) |
| 5 | Linux desktop (FUSE existant, Secret Service, intégration au bureau) |

Le lot 1 passe volontairement par WebDAV : aucun code de système de fichiers à écrire,
donc toute la chaîne (dépôt, import du cœur, agent, coffre, installeur) est validée de
bout en bout avant WinFsp. Windows d'abord : c'est là que la CLI pose le plus de
problèmes.

## 7. Lot 0 — rendre le cœur de `retyc-cli` importable

**État au 2026-11-20 : réalisé et fusionné sur `master`** de `retyc-cli` (commit
`b077a3bf73323a5e064b588c18bc01ce8656e6a0`, PR #104). Aucune version étiquetée ne le
contient encore (dernière étiquette : `v1.6.3`, antérieure) : le client épingle ce
commit par pseudo-version tant qu'une étiquette n'existe pas.
`internal/` est devenu `pkg/` ; la section « Importable core (`pkg/`) » du `CLAUDE.md`
de `retyc-cli` décrit les règles et les points d'entrée (`pkg/dav`, `pkg/diag`,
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
1. Installation : un installeur signé ; une icône Retyc apparaît près de l'horloge.
2. Premier lancement : fenêtre « Se connecter » → le navigateur s'ouvre →
   l'utilisateur s'identifie → retour automatique à l'application.
3. « Saisissez la passphrase de votre clé » (une seule fois sur ce poste).
4. Un lecteur « Retyc » apparaît dans l'Explorateur : un dossier par dataroom.
5. Démarrages suivants : l'agent se lance avec la session, le lecteur est là,
   sans rien demander.

Menu de l'icône : Ouvrir le lecteur · État · Réglages · Se déconnecter · Quitter
```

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
  | Windows | Clé non exportable liée au TPM qui enveloppe l'identité ; repli DPAPI (portée utilisateur) sans TPM | 1 |
  | macOS | Trousseau, accès réservé à l'application signée | 4 |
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
  jeton, démonte.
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

### 8.4 Montage (lot 1 : WebDAV local)

- L'agent démarre l'adaptateur WebDAV de `retyc-cli` (lot 0) sur `127.0.0.1`, port
  libre choisi au démarrage, et demande à Windows de le connecter comme lecteur réseau
  nommé « Retyc ». À l'arrêt ou à la déconnexion : démontage propre.
- **Authentification obligatoire** sur ce serveur local, avec un secret aléatoire par
  démarrage, jamais écrit sur disque : sur une machine partagée (RDS, poste
  multi-utilisateur) un autre compte peut joindre `127.0.0.1`.
- Lettre de lecteur : première libre en partant de `R:` **[proposé]**, mémorisée.
- **[à vérifier] — premier travail du lot, avant tout le reste**, sur Windows 10 et 11 :
  1. le client WebDAV de Windows (service WebClient) est-il présent et démarrable sans
     droits admin ;
  2. accepte-t-il l'authentification vers `http://127.0.0.1` (l'authentification
     Basic sur HTTP non chiffré est réputée refusée par défaut) et sinon quel schéma
     passe ;
  3. quelle est la taille maximale de fichier réellement lisible et inscriptible sans
     modifier le registre machine (un plafond par défaut de l'ordre de 50 Mo est
     réputé exister) ;
  4. débit et comportement sur un dossier de quelques milliers d'entrées ;
  5. ~~ce que Windows écrit sur le disque à cause du montage~~ : abandonné (voir
     « Cache de Windows », § 12) ; le constat partiel est dans
     `docs/measurements/2026-11-windows-webdav-results.md`.

  Ces mesures servent à qualifier le montage WebDAV (limites, performances). Leur
  résultat est rapporté au porteur du projet avant de poursuivre.

### 8.5 Installation et mise à jour

- Installeur Windows signé (le certificat de signature de code est à fournir par le
  porteur du projet). Installation par utilisateur sans droits admin **[proposé]** ;
  un paquet MSI par machine pour les DSI viendra avec le lot 2, qui exige de toute
  façon des droits admin pour WinFsp.
- Lancement automatique à l'ouverture de session, désactivable dans les réglages.
- Mise à jour **[proposé]** : l'agent vérifie la présence d'une version plus récente
  et la signale ; la mise à jour automatique silencieuse n'est pas dans le lot 1.
- L'agent est construit avec une version (`cmd.Version` ou son équivalent après le
  lot 0) : l'API répond 426 à un client sous sa version minimale ; ce cas affiche
  « mise à jour requise ».
- Environnement **[proposé]** : API de production par défaut ; URL de l'API
  modifiable par un fichier de configuration ou une stratégie d'entreprise, pas par
  l'interface.

### 8.6 Critères d'acceptation du lot 1

1. Sur un Windows 11 vierge, sans droits admin, un utilisateur non technique obtient
   son lecteur en suivant uniquement les écrans (validation interne : le lot 1 n'est
   pas diffusé, § 12).
2. Après redémarrage du poste, le lecteur est présent sans saisie.
3. Ouvrir, modifier et enregistrer un document bureautique depuis le lecteur
   fonctionne ; copier un dossier vers le lecteur fonctionne.
4. Changer la passphrase dans l'application web fait redemander la passphrase à
   l'agent en moins de 5 minutes ; une rotation de clé aussi.
5. « Se déconnecter » ne laisse ni identité ni jeton dans le coffre, ni lecteur.
6. Aucun secret ni nom de fichier dans les journaux de l'agent (test automatisé).
7. Un autre compte Windows de la même machine ne peut pas lire le lecteur ni le
   serveur local.

## 9. Lots suivants (cadrage, à spécifier séparément)

- **Lot 2 — WinFsp** : nouvel adaptateur au-dessus de `vfs` (le pilote `retycfs` est
  spécifique à go-fuse et Linux, il sert de référence de comportement, pas de code à
  porter tel quel). Reprendre ses règles : pas de cache de données, écritures par
  `vfs.Spool`, table d'erreurs unique. Choix automatique WinFsp / WebDAV selon ce qui
  est installé.
- **Lot 3 — menu contextuel et transferts** : commencer simple (verbe de registre par
  utilisateur sous Windows, qui apparaît dans « Afficher plus d'options » sous
  Windows 11) ; l'extension shell empaquetée et signée vient ensuite. Le parcours
  après le clic (destinataires, passphrase de transfert, expiration, ou dépôt dans
  une dataroom) **reste à définir avec le porteur du projet**.
- **Lot 4 — macOS** : FUSE-T, trousseau, notarisation, action rapide du Finder.
- **Lot 5 — Linux desktop** : pilote FUSE existant, Secret Service, action `.desktop`.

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
- Mécanique exacte de l'enveloppe TPM / DPAPI et de Windows Hello.
- Forme précise des points d'injection du lot 0.
- Stratégie de tests (au minimum : tests unitaires de la machine à états et du
  contrôle de clé ; test de bout en bout sur une machine Windows).

## 12. Décisions issues de la relecture « constructeur » (2026-11-20)

- **Cache de Windows [décidé, corrigé le 2026-11-20].** Une version précédente de ce
  document attribuait à tort au porteur du projet l'interdiction d'un montage qui fait
  écrire Windows en clair sur le disque. Ce n'est pas le cas : le poste appartient à
  l'utilisateur, ce que Windows y met en cache (par exemple `TfsStore` du client
  WebDAV) est de son ressort, pas de celui de l'agent. Conséquences :
  - WebDAV est un montage acceptable tel quel, sans avertissement ni confirmation.
  - La première diffusion n'attend plus le lot 2 pour cette raison. WinFsp reste le
    montage préféré sous Windows pour ses capacités (taille de fichier, performances,
    pas de dépendance au service WebClient).
  - Même logique pour la synchronisation visée à terme (approche B) : les fichiers
    déchiffrés sur le disque du poste sont attendus.
  - Reste interdit : secrets (passphrase, identité, jeton) en clair, et noms de
    fichiers ou de datarooms dans les journaux de l'agent (§ 8.3).
- **Licence [décidé].** Le client graphique est ouvert, sous licence MIT, comme
  `retyc-cli`. **[à vérifier]** par le constructeur : que l'exception « logiciel
  libre » de WinFsp couvre bien un client MIT redistribuant WinFsp dans son
  installeur, et les conditions de redistribution de FUSE-T (lot 4).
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
