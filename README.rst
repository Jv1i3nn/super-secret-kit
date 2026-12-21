======================
Super Secret Kit (SSK)
======================

.. |release-badge| image:: https://github.com/Jv1i3nn/super-secret-kit/releases/latest/download/version.svg
   :alt: Dernière version publiée
   :target: https://github.com/Jv1i3nn/super-secret-kit/releases/latest

.. |go-badge| image:: https://img.shields.io/badge/Go-1.26%2B-00ADD8
   :alt: Go 1.26 ou plus récent
   :target: https://go.dev/

.. |license-badge| image:: https://img.shields.io/badge/Licence-MIT-green
   :alt: Licence MIT
   :target: https://opensource.org/license/mit

|release-badge| |go-badge| |license-badge|

Un outil CLI complet fournissant une gestion sécurisée des identifiants et une intégration transparente avec les services Jira, Tempo, Horoquartz et Arkevia.

.. contents:: Table des matières
   :depth: 3
   :local:

===============
Fonctionnalités
===============

🔐 **Sécurité**
--------------
- Chiffrement AES-GCM pour les nouveaux identifiants, avec lecture du format AES-CBC historique
- Base de données locale sécurisée avec données sensibles chiffrées
- Stockage local des identifiants Jira, Tempo et Arkevia

⏱️ **Gestion du temps**
-----------------------
- Saisie automatisée du temps dans Jira/Tempo
- Filtrage intelligent (ignore les week-ends et jours fériés français)
- Vérification des entrées existantes pour éviter les doublons
- Sélection interactive des tickets
- Remplissage automatique des trous de saisie récents
- Opérations par lot avec plages de dates
- Recherche de tickets Jira par JQL et publication de commentaires Markdown
- Génération de contexte Jira pour briefing et inspection par agent de code
- Consultation des compteurs Horoquartz et déclaration de télétravail, CP, RTT et récupération

📄 **Gestion documentaire**
--------------------------
- Recherche et récupération de documents Arkevia
- Téléchargement PDF pour bulletins de paie et documents
- Sélection interactive de documents
- Ouverture automatique du fichier après téléchargement

🎯 **Expérience utilisateur**
----------------------------
- Workflows CLI interactifs
- Sortie colorisée dans le terminal
- Mode verbose pour le débogage
- Alias de commandes pour une utilisation rapide

============
Installation
============

Prérequis
---------

- Go 1.26.1 ou supérieur
- Make (pour compiler depuis les sources)
- Git

Depuis les sources
------------------

Cloner le dépôt et compiler :

.. code-block:: bash

   git clone https://github.com/Jv1i3nn/super-secret-kit.git
   cd super-secret-kit
   make build

Le binaire sera disponible dans ``bin/ssk``. Pour l’exécuter sans installation :

.. code-block:: bash

   ./bin/ssk --help

Installation système
--------------------

.. code-block:: bash

   make install

Cela installe le binaire dans ``$GOBIN`` si cette variable est définie, sinon dans ``$(go env GOPATH)/bin/ssk``. Ajoutez ce répertoire à votre ``PATH`` pour utiliser ``ssk`` directement.

Package Debian
--------------

Compiler et installer le package Debian :

.. code-block:: bash

   # Pour AMD64
   make VERSION=1.0.0 build-deb
   sudo dpkg -i bin/ssk_1.0.0_amd64.deb

   # Pour ARM64
   make VERSION=1.0.0 build-deb-arm64
   sudo dpkg -i bin/ssk_1.0.0_arm64.deb

   # Pour Raspberry Pi Zero (ARMv6 32 bits / armhf)
   make VERSION=1.0.0 build-deb-armv6
   sudo dpkg -i bin/ssk_1.0.0_armhf.deb

Package macOS
-------------

Compiler et installer le package macOS :

.. code-block:: bash

   # Pour Mac Intel
   make VERSION=1.0.0 build-pkg
   sudo installer -pkg bin/ssk-1.0.0-amd64.pkg -target /

   # Pour Mac Apple Silicon
   make VERSION=1.0.0 build-pkg-arm64
   sudo installer -pkg bin/ssk-1.0.0-arm64.pkg -target /

   # Binaire universel (Intel + Apple Silicon)
   make VERSION=1.0.0 build-pkg-universal
   sudo installer -pkg bin/ssk-1.0.0-universal.pkg -target /

Mise à jour
-----------

Pour une installation par package (``.deb`` ou ``.pkg``), télécharger et installer la dernière release GitHub :

.. code-block:: bash

   ssk update

La commande demande le mot de passe ``sudo`` pour installer le package. Elle n'installe que si la release est plus récente que la version installée. Une installation depuis les sources se met à jour avec ``git pull && make install``.

``ssk update --check`` indique seulement si une nouvelle version existe. Chaque commande affiche aussi un message sur ``stderr`` lorsqu'une nouvelle version est disponible (vérification au plus une fois par jour, en terminal uniquement, mise en cache dans ``~/.ssk/latest-version``).

Compilation multi-plateformes
-----------------------------

Compiler pour plusieurs plateformes simultanément :

.. code-block:: bash

   make cross-compile

Les binaires seront disponibles dans ``bin/`` :

- ``ssk-linux-amd64``
- ``ssk-linux-armv6``
- ``ssk-darwin-amd64``
- ``ssk-darwin-arm64``

=============
Configuration
=============

Configuration initiale
----------------------

Exécuter la commande d'initialisation pour configurer SSK :

.. code-block:: bash

   ssk init

Cela crée le répertoire de configuration dans ``~/.ssk/`` avec :

- ``data.db`` - Base de données SQLite locale
- ``.passphrase`` - Clé locale utilisée pour le chiffrement

Le fichier ``config.yaml`` est optionnel. L'URL Jira est demandée à la première utilisation d'une commande Jira ou Tempo si elle n'est pas déjà configurée.

Chiffrement local
-----------------

Les nouveaux identifiants et sessions Horoquartz sont chiffrés avec AES-GCM au format ``ssk:v2:``. La clé utilise le nom de machine et la totalité de la passphrase ; toute modification des données chiffrées est détectée.

Le format historique AES-CBC compatible PHP reste lisible, sans réécriture automatique des données existantes. Ce format tronquait la clé à 32 octets : avec un nom de machine long, la passphrase pouvait être partiellement ou entièrement ignorée. Réenregistrer les identifiants et renouveler les sessions permet de les stocker au nouveau format.

Les anciennes versions de SSK et l'implémentation PHP ne peuvent pas lire le nouveau format. Conservez le fichier ``.passphrase`` et le nom de machine pour continuer à déchiffrer vos données.

URL Jira
--------

La première utilisation d'une commande ``ssk jira``, de ``ssk logtime`` ou de ``ssk autofill-time-gaps`` demande l'URL de votre site Jira et l'enregistre dans ``~/.ssk/.env`` :

.. code-block:: dotenv

   JIRA_API_URL="https://your-team.atlassian.net"

Les utilisations suivantes relisent ce fichier sans demander à nouveau l'URL. Les tokens et mots de passe restent chiffrés dans ``data.db`` ; ``.env`` contient les URL des services. Vous pouvez aussi créer ou modifier cette entrée directement. Le fichier est créé avec des permissions privées, et ses autres entrées sont conservées.

La variable d'environnement ``JIRA_API_URL`` a priorité sur ``jira_api_url`` dans ``config.yaml``, qui a elle-même priorité sur ``~/.ssk/.env``. Les URL Jira déjà configurées restent utilisables. Aucun site Jira n'est prédéfini.

Pour une utilisation automatisée sans entrée interactive, configurez l'URL à l'avance. La question initiale est affichée sur ``stderr`` pour préserver la sortie Markdown des commandes Jira.

URL Horoquartz
--------------

Les commandes ``ssk temporh`` (compteurs, télétravail, CP, RTT, récupération et liste des congés) demandent aussi leur URL à la première utilisation et l'enregistrent dans le même fichier ``~/.ssk/.env`` :

.. code-block:: dotenv

   HOROQUARTZ_URL="https://your-team.cloud-horoquartz.fr"

La variable d'environnement ``HOROQUARTZ_URL`` a priorité sur ``horoquartz_url`` dans ``config.yaml``, puis sur la valeur enregistrée dans ``.env``. Aucun site Horoquartz n'est prédéfini.

URL CSE
-------

La commande ``ssk cse advent`` demande à la première utilisation l'URL de la page du site CSE qui mène au calendrier de l'avent, et l'enregistre dans ``~/.ssk/.env`` :

.. code-block:: dotenv

   CSE_ADVENT_URL="https://your-cse.example.com/com/page/1234"

La variable d'environnement ``CSE_ADVENT_URL`` a priorité sur ``cse_advent_url`` dans ``config.yaml``, puis sur la valeur enregistrée dans ``.env``. Aucun site CSE n'est prédéfini.

Fichier de configuration
------------------------

Le fichier de configuration optionnel se trouve dans ``~/.ssk/config.yaml``.

Vous pouvez spécifier un fichier de configuration personnalisé :

.. code-block:: bash

   ssk --config /chemin/vers/config.yaml <commande>

Multi-espace Jira (workspaces)
------------------------------

Par défaut, les commandes ``jira`` utilisent l'espace ``default`` et l'URL configurée ci-dessus. Pour inspecter un ticket sur un autre site Jira, utilisez le flag global ``--workspace`` :

.. code-block:: bash

   ssk jira inspect PROJ-123 --workspace autre-espace

Tous les espaces réutilisent les identifiants enregistrés sous ``jira``. Le même compte et le même token doivent donc avoir accès à chacun des sites configurés. ``--workspace`` change l’URL cible et ne sélectionne pas un autre token.

Les espaces supplémentaires sont définis dans ``jira_workspaces`` (URL du site Jira par nom d'espace). Pour en ajouter ou en modifier, éditez ``~/.ssk/config.yaml`` :

.. code-block:: yaml

   jira_workspaces:
     autre-espace: https://other-team.atlassian.net/

===========
Utilisation
===========

Afficher toutes les commandes disponibles :

.. code-block:: bash

   ssk

Obtenir de l'aide pour une commande spécifique :

.. code-block:: bash

   ssk <commande> --help

Commandes disponibles
---------------------

``init``
~~~~~~~~

Initialiser la configuration et la base de données SSK.

.. code-block:: bash

   ssk init

``credentials``
~~~~~~~~~~~~~~~

Gérer les identifiants pour les services Jira, Tempo et Arkevia.

.. code-block:: bash

   # Définir les identifiants Jira
   ssk credentials set jira <email> <api-token>

   # Définir les identifiants Tempo
   ssk credentials set jira_tempo <api-token>

   # Définir les identifiants Arkevia
   ssk credentials set arkevia <nom-utilisateur> <mot-de-passe>

   # Lister les identifiants stockés
   ssk credentials list

   # Supprimer les identifiants d'un service
   ssk credentials delete jira

``logtime`` (alias : ``tas_pas_timeshIte``)
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Enregistrer les entrées de temps dans Jira/Tempo avec filtrage intelligent.

**Fonctionnalités :**

- Ignore automatiquement les week-ends
- Ignore automatiquement les jours fériés français
- Vérifie les entrées de temps existantes
- Enchaîne les entrées d'une journée sans chevauchement : chaque entrée prend le premier créneau libre à partir de 08:00 (entre ou après celles déjà saisies). S'il n'y en a aucun avant minuit, elle commence à 08:00 et l'aperçu l'indique par ⚠️
- Sélection interactive des tickets

.. code-block:: bash

   # Saisie de temps interactive (sélectionner un ticket parmi les tickets assignés)
   ssk logtime

   # Enregistrer 8 heures aujourd'hui sur un ticket spécifique
   ssk logtime --ticket PROJ-123

   # Enregistrer 4 heures pour un jour spécifique
   ssk logtime --ticket PROJ-123 --day 2025-01-15 --hours 4

   # Enregistrer une semaine complète
   ssk logtime --ticket PROJ-123 --from 2025-01-01 --to 2025-01-05

   # Enregistrer une absence
   ssk logtime --off --day 2025-01-20

   # Enregistrer sans confirmation
   ssk logtime --ticket PROJ-123 --no-confirmation

**Options disponibles :**

- ``--ticket <clé>`` - Clé du ticket Jira (ex: PROJ-123)
- ``--day <date>`` - Jour unique au format AAAA-MM-JJ (par défaut : aujourd'hui)
- ``--from <date>`` - Date de début pour une plage (AAAA-MM-JJ)
- ``--to <date>`` - Date de fin pour une plage (AAAA-MM-JJ)
- ``--hours <n>`` - Heures à enregistrer (1-8, par défaut : 8)
- ``--off`` - Enregistrer sur TOT-1 (absence)
- ``--no-confirmation`` - Ignorer la confirmation
- ``--reset-credentials-jira`` - Réinitialiser les identifiants Jira
- ``--reset-credentials-tempo`` - Réinitialiser les identifiants Tempo

``autofill-time-gaps``
~~~~~~~~~~~~~~~~~~~~~~

Compléter automatiquement les jours récents qui n'atteignent pas 8h dans Tempo.

**Comportement :**

- Vérifie aujourd'hui et les 5 jours précédents
- Ignore les week-ends et jours fériés
- Ignore les jours déjà à 8h ou plus
- Choisit automatiquement le ticket Jira assigné le plus récemment modifié
- N'utilise un ticket que s'il existait déjà ce jour-là et n'était pas encore terminé
- Fonctionne sans interaction une fois l’URL Jira et les identifiants configurés
- Place l'entrée ajoutée dans le premier créneau libre de la journée à partir de 08:00 (08:00 avec un avertissement si aucun ne tient avant minuit)

.. code-block:: bash

   # Exécution réelle
   ssk autofill-time-gaps

   # Prévisualisation sans créer de worklog Tempo
   ssk autofill-time-gaps --dry-run

**Options disponibles :**

- ``--dry-run`` - Afficher ce qui serait complété sans créer de worklogs Tempo

Skill Claude Code ``monthly-timesheet``
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Le dossier ``skills/monthly-timesheet`` contient une skill Claude Code qui prépare la saisie Tempo d'un mois. Elle reconstitue le travail jour par jour à partir des sessions Claude Code et des commits git, ajoute les congés de ``ssk temporh absences``, propose les tickets et les heures, puis lance ``ssk logtime`` une fois la proposition validée.

.. code-block:: bash

   # Installer la skill pour l'utilisateur courant
   ln -s "$PWD/skills/monthly-timesheet" ~/.claude/skills/monthly-timesheet

Les règles propres à chacun (quel travail va sur quel ticket, ce qui est personnel, conventions de création des tickets) se décrivent en Markdown dans ``~/.ssk/timesheet-rules.md``, hors du dépôt. Sans ce fichier, la skill les demande.

Variables utiles aux scripts :

- ``PROJECTS_DIR`` - Dossier des dépôts git à parcourir (par défaut : ``~/Projects``)
- ``AUTHOR`` - Email exact de l’auteur des commits (par défaut : ``user.email`` de chaque dépôt)
- ``TZ`` - Fuseau des horaires de session (par défaut : celui du système)
- ``SSK`` - Binaire ``ssk`` lancé par ``log_plan.py`` (par défaut : ``ssk``)

Tests des scripts : ``python3 -m unittest skills/monthly-timesheet/scripts/test_log_plan.py``

Options communes Jira
~~~~~~~~~~~~~~~~~~~~~

Les commandes ``jira`` partagent ces options :

- ``--workspace <nom>`` - Espace de travail Jira à cibler (par défaut : ``default``)
- ``--timeout <durée>`` - Délai global des appels Jira (par défaut : ``2m``)

Chaque requête HTTP est limitée à 30 secondes ; les lectures ont au maximum trois
tentatives. La création de commentaires n'est jamais retentée. Une interruption
annule les appels Jira en cours ; les questions de configuration et les autres
commandes conservent leur comportement d'interruption habituel.

``jira query``
~~~~~~~~~~~~~~

Rechercher des tickets avec une requête JQL. Les résultats sont regroupés par statut et triés par clé de ticket.

.. code-block:: bash

   ssk jira query 'assignee = currentUser() AND resolution = Unresolved'
   ssk jira query 'project = PROJ ORDER BY updated DESC' --workspace autre-espace
   ssk jira query 'project = PROJ ORDER BY updated DESC' --format json

``--format json`` conserve l'ordre de recherche ; la sortie texte reste regroupée
par statut. Les résultats sont paginés et dédupliqués. Une erreur ou un dépassement
de 100 pages fait échouer la commande sans résultats partiels.

``jira briefing``
~~~~~~~~~~~~~~~~~

Générer un contexte Jira déterministe en Markdown pour un agent de code.

La commande récupère les tickets Jira assignés à l'utilisateur courant, non terminés, mis à jour dans les 30 derniers jours. Elle imprime uniquement le contexte source sur ``stdout`` : elle ne génère pas elle-même un briefing final en prose et n'appelle aucun LLM.

.. code-block:: bash

   # Générer le contexte Jira avec la limite par défaut de 10 tickets
   ssk jira briefing

   # Limiter le contexte aux 3 tickets les plus récemment mis à jour
   ssk jira briefing --max-tickets 3

   # Afficher les étapes de récupération sur stderr
   ssk --verbose jira briefing

   # Cibler un autre espace de travail Jira
   ssk jira briefing --workspace autre-espace

**Options disponibles :**

- ``--max-tickets <n>`` - Nombre maximum de tickets Jira à inclure (par défaut : 10)

``jira inspect``
~~~~~~~~~~~~~~~~

Générer un contexte complet pour un ticket Jira et ses tickets liés.

La commande récupère le ticket demandé, puis les tickets liés par parent, sous-tâches et liens Jira. La recherche suit les relations en largeur avec une profondeur et une limite configurable. La sortie est un Markdown déterministe destiné aux agents de code.

.. code-block:: bash

   # Inspecter un ticket et ses relations directes
   ssk jira inspect PROJ-123

   # Limiter l'inspection aux relations directes
   ssk jira inspect PROJ-123 --depth 1

   # Augmenter la limite de tickets liés récupérés
   ssk jira inspect PROJ-123 --max-related 20

   # Afficher les étapes de récupération sur stderr
   ssk --verbose jira inspect PROJ-123

   # Cibler un autre espace de travail Jira
   ssk jira inspect PROJ-123 --workspace autre-espace

   # Exporter uniquement le ticket demandé en JSON
   ssk jira inspect PROJ-123 --depth 0 --format json

   # Réduire le contexte et désactiver le panneau de développement
   ssk jira inspect PROJ-123 --description-lines 10 --comments-limit 5 \
     --comment-chars 2000 --include-development=false

   # Télécharger les pièces jointes et médias intégrés
   ssk jira inspect PROJ-123 --download-attachments ./jira-artifacts/PROJ-123

**Options disponibles :**

- ``--format markdown|json`` - Format de sortie (par défaut : ``markdown``)
- ``--description-lines <n>`` - Premières lignes du texte normalisé de la description (0 : sans limite explicite)
- ``--comment-chars <n>`` - Maximum de caractères Unicode par commentaire retenu (0 : sans limite explicite)
- ``--include-development=false`` - Désactive tous les appels au panneau de développement (activés par défaut)
- ``--changes-since <date>`` / ``--changes-until <date>`` - Changements dans la période
- ``--comments-since <date>`` / ``--comments-until <date>`` - Commentaires créés ou modifiés dans la période
- ``--comments-limit <n>`` - Nombre de commentaires les plus récents après filtrage (0 : sans limite explicite)
- ``--depth <n>`` - Profondeur de parcours des relations Jira (par défaut : 2)
- ``--max-related <n>`` - Nombre maximum de tickets liés à récupérer, hors ticket racine (par défaut : 10)
- ``--download-attachments <répertoire>`` - Télécharge les pièces jointes Jira et indique les chemins locaux dans la sortie

Les bornes sont des dates RFC 3339 avec fuseau explicite : ``since`` est inclus,
``until`` exclu. Une borne haute exige la borne basse correspondante ; omise, elle
vaut le début de la commande. Les options s'appliquent à tous les tickets parcourus.

Une période de commentaires ou un ``--comments-limit``/``--comment-chars`` explicite
(même 0) active leur récupération complète avant filtrage et limites. Sans ces
options, les commentaires intégrés peuvent être incomplets. Les limites de volume
négatives sont refusées ; zéro conserve les budgets de sécurité du Markdown.

Sortie JSON Jira
~~~~~~~~~~~~~~~~

``query``, ``inspect`` et ``activity`` acceptent ``--format json`` : un seul document
sur ``stdout``, avec les diagnostics sur ``stderr``. La sortie est versionnée
(``schema_version: 1``) et contient les champs normalisés et l'identité des tickets
par espace/site et ID Jira. Une valeur indisponible vaut ``null`` ; une collection
connue vide vaut ``[]``.

``retrieval_complete`` décrit la sélection visible récupérée. ``output_truncated``
et ``warnings`` signalent les extraits et limites ; les coupes de descriptions,
de nombre de commentaires et de corps sont indiquées séparément. Les champs et
corps de commentaires restent leurs versions courantes, distinctes des événements
datés : l'export ne reconstitue pas un instantané historique.

``jira activity``
~~~~~~~~~~~~~~~~~

Exporter les tickets potentiellement actifs sur une période, avec leurs champs
courants, changements et commentaires datés. La sortie par défaut est en Markdown.

.. code-block:: bash

   # Activité depuis une date, en Markdown
   ssk jira activity --since 2026-11-01T00:00:00Z

   # Activité des projets DEMO et TEST
   ssk jira activity --since 2026-11-01T00:00:00Z --projects DEMO,TEST

   # Export JSON compact sur une période
   ssk jira activity --since 2026-10-21T10:00:00Z --until 2026-10-28T11:00:00Z \
     --format json --workers 6 --description-lines 10 --comments-limit 5 \
     --comment-chars 2000 --include-development=false

``--since`` est obligatoire, en RFC 3339 avec fuseau. ``--until`` est exclu et vaut
le début de la commande s'il est omis. ``--workers`` accepte 1 à 32 récupérations
simultanées (6 par défaut). Les contrôles de volume d'``inspect`` sont aussi
disponibles. Toutes les sources utilisent cette même période ; les bornes
indépendantes ``--changes-*``/``--comments-since/until`` ne sont pas acceptées.

``--projects`` limite la recherche JQL aux projets indiqués avant de récupérer
les historiques, les commentaires et les données de développement. Sans cette
option, la recherche couvre tous les projets accessibles. Séparez les clés par
des virgules. Chaque clé doit commencer par une lettre ASCII et contenir
uniquement des lettres ASCII et des chiffres. Les espaces autour des clés et
les doublons sont ignorés, les clés sont converties en majuscules et les
entrées vides sont refusées.

La recherche conserve les candidats mis à jour depuis la borne basse, y compris
après ``until``, puis filtre leurs événements sur la période. Les candidats sans
preuve datée sont signalés.

``--history-limit`` fixe un plafond par ticket et par source (200 entrées par
défaut). Dès la première page, la commande compare le total visible sur toute
la vie du ticket au plafond, avant le filtrage par date. Si le journal des
modifications ou les commentaires dépassent ce plafond, les deux historiques
du ticket sont écartés. Les champs courants et la date de création restent
disponibles. Le rapport signale les compteurs incomplets et les tickets concernés
(``history_limit_exceeded``, ``history_skipped`` et ``skipped_histories`` en JSON).

``--history-limit 0`` désactive le plafond en nombre d'entrées. La limite de
100 pages par source et par ticket reste applicable et produit le même
avertissement. Les autres erreurs de collecte obligatoire, y compris un échec
de la recherche des candidats, interrompent toujours la commande sans rapport
partiel.

La sortie est déterministe. Les statuts courants sont comptés séparément des
créations, transitions et commentaires nouveaux/édités, avec des unités explicites.
Les compteurs et la chronologie utilisent les données correspondantes avant les
limites d'extraits ; les corps restent leurs versions courantes. La complétude
concerne les sources visibles, sans reconstituer les données supprimées ou masquées.

``jira comment``
~~~~~~~~~~~~~~~~

Publier un commentaire sur un ticket Jira.

Le commentaire est saisi en Markdown côté CLI, puis converti en Atlassian Document Format avant l'envoi à l'API Jira. Les éléments Markdown courants sont rendus dans l'interface Jira : titres, paragraphes, listes, citations, blocs de code, liens, gras, italique et code inline.

.. code-block:: bash

   # Publier un commentaire simple
   ssk jira comment PROJ-123 'hello world'

   # Publier un commentaire Markdown
   ssk jira comment PROJ-123 '## Analyse

   - Point important
   - Voir [la PR](https://github.com/example/repo/pull/123)

   ```go
   fmt.Println("hello")
   ```'

   # Publier le contenu d'un fichier Markdown
   ssk jira comment PROJ-123 "$(cat comment.md)"

   # Publier sur un ticket d'un autre espace de travail Jira
   ssk jira comment PROJ-123 'hello world' --workspace autre-espace

``arkevia`` (alias : ``payslip``, ``la_moula``)
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Télécharger des documents depuis le service Arkevia.

.. code-block:: bash

   # Sélection interactive de documents
   ssk arkevia

   # Télécharger le dernier document
   ssk arkevia --latest
   ssk la_moula --latest

   # Télécharger tous les bulletins d'un mois (un mois peut en contenir plusieurs)
   ssk arkevia --year 2026 --month 5
   ssk payslip -y 2026 -m 5

   # Télécharger tous les documents d'une année entière
   ssk arkevia --year 2026

   # Lister les documents disponibles sans télécharger (non interactif)
   ssk arkevia --list
   ssk arkevia --list --rows 24

   # Télécharger vers un répertoire spécifique
   ssk arkevia --latest --output ~/Documents

**Options disponibles :**

- ``--output <dossier>`` ou ``-o <dossier>`` - Répertoire de destination (par défaut : ``~/.ssk/payslip``)
- ``--latest`` ou ``-l`` - Télécharger le dernier document
- ``--year <année>`` ou ``-y <année>`` - Télécharger tous les documents de cette année (ex : ``2026``)
- ``--month <mois>`` ou ``-m <mois>`` - Télécharger tous les documents de ce mois, 1-12 (nécessite ``--year``)
- ``--list`` - Lister les documents disponibles sans télécharger
- ``--rows <n>`` ou ``-n <n>`` - Nombre de documents récents à lister/proposer (par défaut : 10)

Un même mois peut contenir plusieurs bulletins (paie scindée en deux). Dans ce cas, ``--year`` et ``--month`` téléchargent **tous** les documents correspondants. ``--month`` seul renvoie une erreur demandant de préciser l'année.

``temporh``
~~~~~~~~~~~

Consulter les compteurs Horoquartz et déclarer du télétravail ou des absences. L’URL du service est demandée à la première utilisation si elle n’est pas configurée. L’authentification passe par le navigateur et la session est conservée dans ``~/.ssk/temporh``.

.. code-block:: bash

   # Consulter les compteurs
   ssk temporh --show-counters
   ssk temporh --show-counters --date 2026-12-31

   # Exporter les compteurs
   ssk temporh --format json
   ssk temporh --format csv > counters.csv

Options des compteurs :

- ``--show-counters`` ou ``-s`` - Afficher les compteurs (comportement par défaut)
- ``--date <date>`` ou ``-d`` - Date de référence (par défaut : 31 décembre de l’année courante)
- ``--format <format>`` ou ``-f`` - ``table``, ``json`` ou ``csv``
- ``--reset-credentials`` ou ``-r`` - Relancer l’authentification

Les sous-commandes suivantes enregistrent une demande dans Horoquartz :

.. code-block:: bash

   # Télétravail : journée, demi-journée ou période
   ssk temporh telework --date 2026-08-03
   ssk temporh telework --date 2026-08-03 --morning
   ssk temporh telework --start 2026-08-03 --end 2026-08-07

   # Congé payé, RTT et récupération
   ssk temporh cp --date 2026-08-03
   ssk temporh rtt --date 2026-08-03 --afternoon
   ssk temporh recup --date 2026-08-03

Options communes à ``telework``, ``cp``, ``rtt`` et ``recup`` :

- ``--date <date>`` ou ``-d`` - Une seule journée, au format AAAA-MM-JJ
- ``--start <date>`` ou ``-s`` et ``--end <date>`` ou ``-e`` - Une période
- ``--morning`` ou ``-m`` / ``--afternoon`` ou ``-a`` - Une demi-journée
- ``--start-morning``, ``--start-afternoon``, ``--end-morning``, ``--end-afternoon`` - Préciser les demi-journées aux limites d’une période
- ``--reset-credentials`` ou ``-r`` - Relancer l’authentification

Pour lister les jours de congé déclarés (CP, RTT salarié ou employeur, récupération), une ligne par jour ouvré avec la journée ou la demi-journée. Les demandes refusées, annulées, neutralisées, en brouillon ou temporaires sont ignorées ; toutes les autres (acceptées, en attente, annulation non acceptée, statut inconnu) sont affichées avec leur statut. Un refus ou une annulation ne masque que la demi-journée concernée. Le télétravail et les jours fériés sont ignorés (fériés passés : ceux de Horoquartz ; fériés à venir : les fériés légaux calculés, donc un congé posé sur un lundi de Pentecôte travaillé n'apparaît qu'une fois ce jour passé), et tout autre motif rencontré est signalé sur la sortie d’erreur. En ``json``, la sortie standard ne contient que le document JSON :

.. code-block:: bash

   ssk temporh absences
   ssk temporh absences --from 2026-12-01 --to 2026-12-31 --format json

- ``--from <date>`` et ``--to <date>`` - Période (par défaut : le mois en cours ; avec ``--from`` seul, jusqu’à la fin de son mois)
- ``--format <format>`` ou ``-f`` - ``table`` ou ``json``
- ``--reset-credentials`` ou ``-r`` - Relancer l’authentification

``cse advent``
~~~~~~~~~~~~~~

Se connecter au site CSE (plateforme ProwebCE), ouvrir la case du jour du calendrier de l'avent et afficher le résultat du tirage (gagné ou perdu, avec le texte affiché sur la case). Si la case du jour est déjà ouverte, la commande affiche seulement son résultat.

.. code-block:: bash

   # Ouvrir la case du jour
   ssk cse advent

   # Saisir à nouveau login et mot de passe
   ssk cse advent --reset-credentials

   # Lancer la commande automatiquement chaque jour, du 1er au 24 décembre
   ssk cse advent --install-cron

   # Retirer le lancement automatique
   ssk cse advent --uninstall-cron

Login et mot de passe sont demandés au premier lancement puis stockés chiffrés dans un enregistrement par site (service ``cse@<schéma>://<hôte>`` de ``CSE_ADVENT_URL``), seulement une fois la connexion vérifiée : la page doit mener au calendrier (une page de maintenance ne suffit pas). Les lancements automatiques ne les envoient qu'à ce site ; un lancement à la main les demande pour un autre site. L'ancien enregistrement unique (``cse``) ne dit rien de son site : il n'est envoyé qu'après confirmation lors d'un lancement à la main (les lancements automatiques refusent), puis supprimé dès que des identifiants sont enregistrés pour un site. Revenir ensuite à une version antérieure redemande le login et le mot de passe. Le site envoie un code par email à la connexion : la session est conservée dans ``~/.ssk/cse_cookies.json`` (cookies reçus en HTTPS, avec leur origine et leurs attributs). Le site laisse aussi un cookie d'appareil, d'environ un mois : tant qu'il est valide, une nouvelle connexion ne redemande pas de code. Seul HTTPS est utilisé, et les formulaires ne sont envoyés qu'à l'hôte de ``CSE_ADVENT_URL``. La dernière adresse choisie pour recevoir le code est mémorisée (service ``cse-email``) et proposée par défaut.

``--install-cron`` utilise anacron s'il est installé (Linux) : la crontab lance ``anacron`` toutes les heures, qui exécute la tâche de ``~/.ssk/cse-advent.anacrontab`` une seule fois par jour, dans l'heure qui suit l'allumage du PC (horodatage dans ``~/.ssk/cse-advent.anacron/``, ``anacron -f -n -d -t ~/.ssk/cse-advent.anacrontab -S ~/.ssk/cse-advent.anacron`` pour forcer tout de suite). Sans anacron (macOS), une entrée cron lance la commande toutes les heures en décembre. En novembre la commande ne fait rien ; après le 24 décembre, sa prochaine exécution retire le lancement automatique, à réinstaller l'année suivante (``--install-cron`` est refusé du 25 décembre à fin octobre). Les entrées crontab installées se terminent par ``# ssk:cse-advent`` : seules celles-ci sont remplacées ou retirées. Relancer ``--install-cron`` remplace l'entrée existante, par exemple après un déplacement du binaire ou un changement d'URL.

Lancée sans terminal, la commande affiche le résultat dans une notification (``notify-send`` sous Linux, ``osascript`` sous macOS) : case ouverte, ou erreur avec la commande à relancer. Une session expirée est rouverte avec les identifiants enregistrés. Si un lancement qui s'est connecté échoue, pendant la connexion (code demandé, mot de passe refusé, page inattendue) ou après (case non reconnue, erreur du jeu), la commande ne saisit pas de code et les lancements automatiques ne se connectent plus (fichier ``~/.ssk/cse-advent.signin-failed``) jusqu'à un lancement réussi : en pratique ``ssk cse advent`` à la main, ou un lancement automatique tant que la session est encore valide. Un site injoignable dès le premier chargement ne bloque rien (aucune connexion tentée) ; ``--uninstall-cron`` retire aussi ce fichier. Un seul lancement automatique à la fois (verrou ``~/.ssk/cse-advent.lock``, libéré à la fin du processus) ; le fichier de pause est réécrit après l'échec d'un lancement automatique, même si un lancement à la main l'a retiré entre-temps. Les refus avant tout envoi (identifiants absents ou site non confirmé) ne mettent pas en pause. ``--reset-credentials`` est refusé sans terminal. Les messages sont aussi dans ``~/.ssk/cse-advent.log`` : une exécution lancée avant l'ouverture de la session graphique n'affiche pas de notification. ``--install-cron`` enregistre le chemin du binaire qui l'exécute (et ``--config`` s'il est fourni) : lancez-le depuis le binaire installé. L'URL retenue à l'installation (variable d'environnement, ``config.yaml`` ou ``.env``) est inscrite dans la tâche planifiée. En cas de changement du site, les pages reçues sont enregistrées dans ``~/.ssk/cse-debug/``.

``commands``
~~~~~~~~~~~~

Lister toutes les commandes disponibles avec leurs alias.

.. code-block:: bash

   ssk commands

``freedom``
~~~~~~~~~~~

Afficher le temps restant avant la date de la liberté (30 juin 2027 à 17h00).
Par défaut, la commande affiche le décompte détaillé complet.

.. code-block:: bash

   # Affichage complet par défaut (avec statistiques calendaires et ouvrées)
   ssk freedom

   # Filtrer par jours ouvrés
   ssk freedom --workdays
   ssk freedom -w

   # Combiner --workdays (-w) avec toutes les autres unités (heures, minutes, secondes)
   ssk freedom -w -H       # Heures ouvrées uniquement
   ssk freedom -w -m       # Minutes ouvrées uniquement
   ssk freedom -w -s       # Secondes ouvrées uniquement

   # Sortie brute (pour les scripts)
   ssk freedom -w -H --raw

**Options disponibles :**

- ``--workdays`` ou ``-w`` - Filtrer le calcul sur le temps ouvré (combinable avec toutes les unités)
- ``--format <type>`` ou ``-f <type>`` - Type de sortie (``jour``, ``ouvrés``, ``heure``, ``minutes``, ``secondes``, ``full``)
- ``--days`` ou ``-d`` - Shortcut pour affichage en jours
- ``--hours`` ou ``-H`` - Shortcut pour affichage en heures
- ``--minutes`` ou ``-m`` - Shortcut pour affichage en minutes
- ``--seconds`` ou ``-s`` - Shortcut pour affichage en secondes
- ``--raw`` ou ``-r`` - Afficher uniquement la valeur numérique brute

Options globales
----------------

``--config <fichier>``
~~~~~~~~~~~~~~~~~~~~~~

Spécifier un chemin de fichier de configuration personnalisé.

.. code-block:: bash

   ssk --config ~/.ssk/custom-config.yaml <commande>

``--verbose`` ou ``-v``
~~~~~~~~~~~~~~~~~~~~~~~

Activer la sortie détaillée pour le débogage.

.. code-block:: bash

   ssk -v <commande>

``--version``
~~~~~~~~~~~~~

Afficher la version actuelle.

.. code-block:: bash

   ssk --version

=============
Développement
=============

Configuration de l'environnement de développement
-------------------------------------------------

1. Cloner le dépôt :

   .. code-block:: bash

      git clone https://github.com/Jv1i3nn/super-secret-kit.git
      cd super-secret-kit

2. Installer les dépendances :

   .. code-block:: bash

      make deps

3. Installer les outils de développement :

   .. code-block:: bash

      # Installer golangci-lint
      go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0

      # Installer air pour le rechargement automatique (optionnel)
      go install github.com/cosmtrek/air@latest

Compilation
-----------

Compiler le projet :

.. code-block:: bash

   make build

Compiler et exécuter :

.. code-block:: bash

   make run

Mode développement avec rechargement automatique :

.. code-block:: bash

   make dev

Tests
-----

Exécuter les tests :

.. code-block:: bash

   make test

Exécuter les tests courts (excluant les tests longs) :

.. code-block:: bash

   make test-short

Exécuter les tests avec détection de race conditions :

.. code-block:: bash

   make test-race

Générer un rapport de couverture :

.. code-block:: bash

   make test-coverage

Visualiser la couverture dans le navigateur :

.. code-block:: bash

   make test-coverage-report

Exécuter les benchmarks :

.. code-block:: bash

   make test-bench

Intégration continue
--------------------

Le workflow ``.github/workflows/ci.yml`` se déclenche à chaque push sur ``main``, sur les pull requests et manuellement depuis GitHub Actions.

Il vérifie :

- Le formatage et le lint avec golangci-lint v2.14.0 et ``.golangci.yml``
- La cohérence et l’intégrité des dépendances Go
- ``go vet``
- Les tests avec détection des courses concurrentes et couverture sur Linux
- La compilation croisée depuis Linux pour macOS Intel et Apple Silicon
- La compilation native du binaire Linux lors d’un déclenchement manuel

Les rapports de couverture sont disponibles dans les artefacts GitHub Actions pendant 7 jours. La version de Go utilisée est celle de ``go.mod``.

Pour reproduire les contrôles localement :

.. code-block:: bash

   make lint
   go mod verify
   go mod tidy -diff
   go vet ./...
   go test -race -count=1 -coverprofile=coverage.out ./...
   make VERSION=ci build
   GOOS=darwin GOARCH=amd64 make VERSION=ci BUILD_DIR=bin/darwin-amd64 build
   GOOS=darwin GOARCH=arm64 make VERSION=ci BUILD_DIR=bin/darwin-arm64 build

Release
-------

Les releases sont automatisées par GitHub Actions via ``.github/workflows/release.yml``.

Le workflow se déclenche lors du push d’un tag ``X.Y.Z`` (sans préfixe ``v``) ou manuellement depuis GitHub Actions en indiquant un tag existant. Le nom du tag est la version transmise aux builds ; un tag d'un autre format fait échouer le workflow. Il construit les packages Debian sur Linux. Sur macOS, il exécute les tests natifs avec détection des courses concurrentes avant de construire les installateurs. Il génère ensuite un badge de version SVG et crée la GitHub Release avec les artefacts attachés.

Publier une release :

.. code-block:: bash

   # Vérifier localement avant publication
   make all

   # Créer et pousser le tag
   git tag 2.0.2
   git push origin 2.0.2

Artefacts produits automatiquement :

- ``ssk_<version>_amd64.deb``
- ``ssk_<version>_arm64.deb``
- ``ssk_<version>_armhf.deb`` (ARMv6 32 bits, Raspberry Pi Zero)
- ``ssk-<version>-amd64.pkg``
- ``ssk-<version>-arm64.pkg``
- ``ssk-<version>-universal.pkg``

Les builds locaux dérivent leur version de Git : un checkout sur un tag affiche ce tag, tandis qu'un commit de développement inclut sa distance au dernier tag et son identifiant court. Pour forcer une version, par exemple dans une intégration externe, utiliser ``make VERSION=2.0.2 install``.

==========================
Automatisation Quotidienne
==========================

Vous pouvez planifier ``ssk autofill-time-gaps`` tous les jours à midi avec ``cron`` sur Linux.

Prérequis
---------

- Le binaire ``ssk`` doit être installé sur la machine
- Les identifiants ``jira`` et ``jira_tempo`` doivent déjà être enregistrés
- Le répertoire ``~/.ssk/`` doit déjà exister sur cette machine
- L’URL Jira doit être configurée dans ``~/.ssk/.env``, ``config.yaml`` ou ``JIRA_API_URL``

Vérifiez d'abord manuellement :

.. code-block:: bash

   ssk autofill-time-gaps --dry-run

Linux avec cron
---------------

Éditer la crontab de l'utilisateur :

.. code-block:: bash

   crontab -e

Ajouter cette ligne pour une exécution tous les jours à ``12:00`` :

.. code-block:: cron

   0 12 * * * /home/<user>/go/bin/ssk autofill-time-gaps >> /home/<user>/.ssk/autofill-time-gaps.log 2>&1

Remarques :

- Remplacez ``/home/<user>/go/bin/ssk`` par le chemin réel du binaire
- Si vous utilisez un fichier de config personnalisé, ajoutez ``--config /chemin/config.yaml``

Conseils
--------

- Commencez avec ``--dry-run`` pendant un ou deux jours avant d'activer l'exécution réelle
- Vérifiez régulièrement le fichier de log

Qualité du code
---------------

Formater le code :

.. code-block:: bash

   make fmt

Exécuter le linter :

.. code-block:: bash

   make lint

Exécuter ``go vet`` :

.. code-block:: bash

   make vet

Exécuter toutes les vérifications de qualité :

.. code-block:: bash

   make all

Cela exécute : clean, deps, fmt, vet, test et build.

Structure du projet
-------------------

.. code-block:: text

   super-secret-kit/
   ├── .github/workflows/      # Tags et releases GitHub Actions
   ├── cmd/                   # Commandes CLI Cobra
   │   ├── root.go            # Commande racine et configuration globale
   │   ├── service_config.go  # Saisie initiale des URL des services
   │   ├── init.go            # Initialisation locale
   │   ├── credentials.go     # Identifiants chiffrés
   │   ├── logtime.go         # Saisie du temps Tempo
   │   ├── autofill_time_gaps.go # Remplissage automatique Tempo
   │   ├── jira.go            # Espaces et client Jira
   │   ├── jira_query.go      # Recherche JQL
   │   ├── briefing.go        # Contexte des tickets assignés
   │   ├── jira_inspect.go    # Inspection d’un ticket et de ses relations
   │   ├── jira_comment.go    # Commentaires Markdown
   │   ├── temporh.go         # Compteurs Horoquartz
   │   ├── temporh_telework.go # Télétravail
   │   ├── temporh_requests.go # CP, RTT et récupération
   │   ├── temporh_absences.go # Liste des congés
   │   ├── arkevia.go         # Documents Arkevia
   │   ├── freedom.go         # Décompte calendaire et ouvré
   │   └── list.go            # Liste des commandes et alias
   ├── internal/
   │   ├── config/            # Configuration YAML, environnement et .env
   │   ├── database/          # SQLite et migrations
   │   ├── models/            # Modèles de données
   │   ├── repository/        # Accès aux données
   │   ├── services/          # Jira, Tempo, Horoquartz, Arkevia et chiffrement
   │   ├── utils/             # Utilitaires système et TOTP
   │   ├── version/           # Version injectée à la compilation
   │   └── web/static/        # Ressources web statiques
   ├── scripts/
   │   ├── postinst           # Post-installation Debian
   │   └── postinstall.macos  # Post-installation macOS
   ├── skills/
   │   └── monthly-timesheet/ # Skill Claude Code de saisie Tempo mensuelle
   ├── build/                 # Artefacts des packages (générés)
   ├── bin/                   # Binaires et packages (générés)
   ├── main.go                # Point d’entrée
   ├── go.mod                 # Module et dépendances Go
   ├── go.sum                 # Sommes de contrôle
   ├── Makefile               # Compilation, tests et installation
   └── README.rst             # Ce fichier

Dépendances
-----------

Dépendances principales :
~~~~~~~~~~~~~~~~~~~~~~~~~

- ``github.com/spf13/cobra`` - Framework CLI
- ``github.com/spf13/viper`` - Gestion de la configuration
- ``gorm.io/gorm`` - ORM pour les opérations base de données
- ``gorm.io/driver/sqlite`` - Driver SQLite
- ``modernc.org/sqlite`` - Implémentation SQLite pure Go

Voir ``go.mod`` pour la liste complète des dépendances.

=====
Alias
=====

SSK supporte les alias de commandes pour une utilisation plus rapide :

- ``logtime`` → ``tas_pas_timeshIte``
- ``arkevia`` → ``payslip``, ``la_moula``
- ``temporh telework`` → ``tt``, ``add-telework``
- ``temporh cp`` → ``conge``, ``conges``, ``add-cp``
- ``temporh rtt`` → ``add-rtt``
- ``temporh recup`` → ``recovery``, ``add-recup``
- ``temporh absences`` → ``leaves``, ``list-absences``

=============
Style de code
=============

- Suivre les conventions Go standard
- Exécuter ``make fmt`` avant de committer
- S'assurer que ``make lint`` passe sans avertissements
- Ajouter des tests pour les nouvelles fonctionnalités
- Mettre à jour la documentation selon les besoins

=======
Support
=======

Pour les problèmes, questions ou contributions :

- **Issues** : https://github.com/Jv1i3nn/super-secret-kit/issues
- **Discussions** : https://github.com/Jv1i3nn/super-secret-kit/discussions
