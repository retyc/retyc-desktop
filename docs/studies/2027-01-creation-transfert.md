# Étude : création d'un transfert et choix des destinataires

Date : 2027-01-01. Statut : **option A retenue, lots 1 à 3 implémentés** ; le lot 4 et les
destinataires récents ne le sont pas. Ce que fait l'écran est décrit dans la spec § 14.2.

Maquette cliquable : ouvrir [`maquette.html`](2027-01-creation-transfert/maquette.html) dans un
navigateur, depuis le dépôt (elle utilise la feuille de style de l'application). Données fictives.

## 1. Conclusion

1. **Garder un seul écran, mais l'alléger**, sur le modèle d'un e-mail : À, Objet, Message. Pas
   d'assistant en étapes : il ajouterait des clics à chaque envoi pour des champs presque tous
   facultatifs.
2. **Remplacer le champ d'adresses** par des pastilles avec suggestions des membres de
   l'organisation pendant la frappe.
3. **Ajouter une page intermédiaire, une seule** : « Choisir dans l'organisation », ouverte à la
   demande.

L'API nécessaire existe et est ouverte à tous les membres, pas seulement aux administrateurs. Ni
le backend ni `retyc-cli/core` ne sont à modifier.

| Aujourd'hui | Proposé |
|---|---|
| ![Écran actuel](2027-01-creation-transfert/actuel.png) | ![Écran proposé](2027-01-creation-transfert/chips.png) |

## 2. Ce qui ne va pas

Diagnostic tiré de la lecture du code et du rendu de la page. Il n'y a eu ni test utilisateur ni
mesure d'usage.

### 2.1 L'écran

- **Il est trop haut.** Avec trois éléments, la carte mesure 819 px, marges de la fenêtre non
  comprises, pour une fenêtre de 820 px (`internal/ui/app.go`). Sur un portable en 1366 × 768, la
  fenêtre est réduite à la zone de travail et le formulaire défile.
- **Tout a le même poids.** Quatre champs empilés, dont trois marqués « facultatif », deux textes
  d'aide permanents et quatre boutons pleine taille. Rien ne montre que des fichiers suffisent
  pour envoyer.
- **Le choix important est caché.** Sans destinataire, on obtient un lien à partager ; avec, Retyc
  envoie des e-mails. Seule une ligne d'aide le dit, et le bouton affiche « Envoyer » dans les
  deux cas.
- **Le formulaire complet s'affiche avant tout fichier**, alors que l'envoi est impossible.

### 2.2 Les destinataires

Un champ de texte libre, lu au moment de l'envoi (`parseRecipients`, `internal/transfer/limits.go`) :

- **Aucun retour pendant la saisie.** Une faute n'apparaît qu'au clic sur « Envoyer », et une
  seule adresse fautive est signalée à la fois.
- **Coller depuis un client de messagerie échoue.** `Jean Dupont <jean.dupont@acme.fr>` est refusé
  avec « Jean » n'est pas une adresse e-mail (vérifié).
- **Il faut connaître l'adresse exacte** d'un collègue : pas de recherche ni de suggestion.
- **La passphrase surprend.** L'utilisateur découvre après l'envoi qu'il doit en transmettre une,
  parce qu'un destinataire n'a pas de clé.

### 2.3 L'application web a déjà avancé

Depuis le 17 décembre 2026 (`975db139`, « Send a transfer like a mail »), elle présente À, Objet et
Message dans un seul cadre, avec des pastilles, une recherche de membres et une phrase qui annonce
le résultat. S'en rapprocher donne le même geste aux utilisateurs des deux.

## 3. Options

| | A. Un écran allégé | B. Assistant en 3 étapes | C. Deux étapes |
|---|---|---|---|
| Principe | Façon e-mail, sélecteur sur une page à part | Fichiers, destinataires, message et options | Fichiers et destinataires, puis le reste |
| Clics après un clic droit, sans rien remplir | 1 | 3 | 2 |
| Charge visuelle | Faible | Très faible | Faible |
| Relire avant d'envoyer | Tout est visible | Demande un récapitulatif | Partiel |
| Retour d'erreur du serveur | Sur place | Renvoyer à la bonne étape | Idem |
| Cohérence avec le web | Oui | Non | Non |

**Recommandation : A.** Par le clic droit, l'étape « fichiers » est déjà faite quand la fenêtre
s'ouvre : un assistant commencerait par une page à passer. B serait préférable si le nombre de
décisions obligatoires augmentait (étiquettes, règles par destinataire) ; ce n'est pas le cas.

## 4. Proposition

### 4.1 L'écran

1. **Sans fichier** : seulement la zone de dépôt et ses deux boutons
   ([capture](2027-01-creation-transfert/vide.png)).
2. **Avec des fichiers** ([capture](2027-01-creation-transfert/compose.png)) :
   - les fichiers tiennent sur une ligne ; « Voir » déplie la liste pour en retirer. Les éléments
     laissés de côté restent signalés d'office ;
   - À, Objet et Message partagent un cadre. « Non chiffré » reste affiché à côté de l'objet : la
     spec l'exige (§ 14.2) ;
   - l'expiration tient sur une ligne ;
   - une phrase annonce ce qui va se passer, et **le bouton dit la même chose** : « Créer le lien »
     ou « Envoyer à 2 personnes ». Oublier les destinataires se voit avant le clic.

La carte fait de 521 à 581 px dans la maquette. Une fenêtre de 560 × 660 suffirait au lieu de
560 × 820 ; au-delà (cinq longues adresses, liste dépliée), la page défile comme aujourd'hui.

### 4.2 Le champ « À »

| Geste | Effet |
|---|---|
| Taper un nom ou une adresse | Jusqu'à 5 membres suggérés ; ↑ ↓ pour choisir, Entrée ou Tab pour valider |
| `,` `;` Entrée, Tab, espace après une adresse, sortie du champ | L'adresse devient une pastille |
| Coller une liste | Une pastille par adresse, y compris `Nom <adresse>` |
| Adresse invalide | Pastille rouge, les autres sont gardées ; un clic la remet en édition |
| Retour arrière dans le champ vide | Retire la dernière pastille |
| Plus de 5 destinataires | Rien n'est perdu : un message dit combien en retirer |

Un membre s'affiche par son nom, avec l'adresse en infobulle
([suggestions](2027-01-creation-transfert/suggest.png), [erreur](2027-01-creation-transfert/error.png)).

### 4.3 Le sélecteur de membres

Le bouton « Organisation… » ouvre [une page](2027-01-creation-transfert/picker.png) avec recherche,
cases à cocher et compteur « 4 sur 5 destinataires ». « Ajouter » revient au transfert, sans rien
perdre de la saisie.

- Un membre sans clé active porte la mention **« passphrase nécessaire »** : il reste
  sélectionnable, car l'API l'accepte.
- Les membres déjà ajoutés sont cochés et grisés.
- Sans organisation, ou si l'utilisateur y est seul, le bouton n'apparaît pas.
- Hors ligne ou en cas d'échec, la saisie d'adresses fonctionne toujours et la page propose de
  réessayer. Le sélecteur ne bloque jamais un envoi.

## 5. Faisabilité

### 5.1 L'API

`GET /organization/members`, d'après le code du backend (`triplesfer`, `goapi/internal/orgapi`,
`5efbc8b6`) ; la route n'a pas été appelée pour cette étude :

| Point | Constat | Conséquence |
|---|---|---|
| Droits | Tout membre connecté ; 400 `NO_ORGANIZATION` sans organisation | Masquer le bouton dans ce cas |
| Recherche | `search`, sur l'adresse, « prénom nom » et « nom prénom » | Convient aux suggestions |
| Accents | Aucun traitement dans la requête SQL (`ILIKE`) | « helene » ne devrait pas trouver « Hélène » : voir ci-dessous |
| Pagination | 20 par page, 100 au plus | Une page suffit aux petites organisations |
| Comptes techniques | `exclude_service_accounts`, `exclude_machine_accounts` | À toujours envoyer |
| Comptes inactifs | Renvoyés aussi | À filtrer dans l'application, comme le web |
| Clés | `keys[].revoked` | Permet « passphrase nécessaire » avant l'envoi |

**Stratégie** : charger une page de 100. Si elle contient toute l'organisation, filtrer localement,
sans tenir compte des accents. Sinon, interroger le serveur à chaque pause de frappe (environ
200 ms, à partir de 2 caractères).

`AdminListMembers`, dans le cœur, vise l'API d'administration : ne pas l'utiliser. Un `client.Get`
direct suffit, comme pour `/user/capabilities/upload`.

### 5.2 Les changements

| Fichier | Changement |
|---|---|
| `internal/transfer/members.go` (nouveau) | Lecture, filtrage et cache en mémoire, vidé au changement de compte comme `limits` |
| `internal/transfer/limits.go` | Lire `Nom <adresse>` et rendre toutes les adresses invalides |
| `internal/ui/bridge.go` | `CheckRecipients(texte)` et `SearchMembers(recherche)` |
| `internal/ui/transferview.go` | Textes en français et en anglais |
| `internal/ui/frontend/` | Champ à pastilles et sélecteur dans un nouveau `recipients.js` ; `transfer.js`, `index.html`, `style.css` |
| `internal/ui/app.go` | Taille de la fenêtre |

- `transfer.Form` ne change pas : la page joint les adresses par des virgules. La validation reste
  en Go, sans seconde règle en JavaScript (celle de la maquette est simplifiée).
- Le sélecteur est un état de la page, pas un nouvel écran Go : la saisie, qui ne vit que dans la
  page, est gardée. Échap doit alors fermer le sélecteur et non la fenêtre (`app.js`).
- Noms et adresses ne vont jamais dans les journaux (§ 8.3). Les noms, choisis par d'autres,
  passent par le même nettoyage que ceux des expéditeurs (`coreui.FileName`) et ne sont affichés
  que comme du texte.
- À tester sous WebView2, WKWebView et WebKitGTK : navigation au clavier, lecteur d'écran, collage.

### 5.3 Limites

- **Le statut d'une adresse externe reste inconnu avant l'envoi.** On ne peut pas annoncer avec
  certitude une passphrase ni la limite de 3 destinataires sans compte. La phrase reste donc au
  conditionnel. Une route qui le dirait révélerait qui a un compte Retyc : à ne pas demander.
- **Certains refus ne nomment pas le destinataire** (« un des destinataires… »). L'adresse ou le
  domaine n'est que dans le texte de l'erreur, pour certains codes. Colorer la bonne pastille
  demanderait un champ structuré dans l'API.

## 6. Découpage

Chaque lot est livrable seul.

| Lot | Contenu | Dépend de |
|---|---|---|
| 1 | Champ à pastilles, collage `Nom <adresse>`, erreurs pendant la saisie | — |
| 2 | Suggestions et sélecteur de membres | 1 |
| 3 | Écran allégé, bouton et phrase selon le cas, fenêtre réduite | — (mieux après 1) |
| 4, facultatif | Règles de l'étiquette par défaut de l'organisation | 3 |

Commencer par 1 et 2 : ils règlent les deux reproches les plus nets. Si un seul lot devait partir,
ce serait le 1.

**Lot 4.** Le serveur applique l'étiquette par défaut de l'organisation même si l'application n'en
envoie pas. Elle peut interdire les transferts sans compte ou limiter l'expiration, et
l'utilisateur ne l'apprend qu'au refus. `GET /organization/labels/available` donne ces règles à
l'avance. Choisir une étiquette, comme sur le web, est un autre sujet.

## 7. À décider

1. **Un écran allégé (A) plutôt qu'un assistant (B) ?** Recommandé : A.
2. **« Titre » devient-il « Objet » ?** Recommandé : oui, comme sur le web. La mention
   « Sans titre » des listes deviendrait alors « Sans objet ».
3. **Suggérer les destinataires récents ?** Utile pour les externes, que l'organisation ne
   contient pas. Recommandé : pas maintenant. Il faudrait les garder sur le poste ou relire les
   transferts envoyés un par un.
