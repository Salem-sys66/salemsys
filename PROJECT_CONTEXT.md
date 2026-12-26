# Contexte Complet — SalemSys & Logiciels SaaS (Sauvegarde Finale du 26/12/2026)

## 1. Architecture Générale & Déploiement
- **Portail principal (salem-sys) :** https://onrender.com (Go + PostgreSQL Neon + fichiers HTML embarqués `//go:embed`).
- **FlexyCore (flexy-core) :** https://onrender.com (SaaS Télécoms & Grossistes, connecté via `FLEXYCORE_API_URL` et `FLEXYCORE_SYNC_SECRET`).
- **Base de données Neon PostgreSQL (`DATABASE_URL` sur Render) :** héberge les demandes clients (`salemsys_inquiries`), les comptes cabinets (`expert_auto_accounts`), les dossiers sinistres sécurisés (`expert_auto_dossiers`), les comptes abonnés Z-Scanner (`zscanner_accounts`) et les cartes enregistrées (`recharge_cards`), tous protégés par **Row-Level Security (RLS)** activé et forcé (`ENABLE` + `FORCE ROW LEVEL SECURITY`).
- **Navigation & Charte unifiées :** ouverture des logiciels et du menu `Sign In` dans la même fenêtre (sans `target="_blank"`), bouton de retour `← Salem-Sys` sur chaque application, et pied de page unifié `© 2026 SalemSys-Éditeur de logiciels métiers & plateformes SaaS`.

## 2. Boîte Privée Administrateur (/admin)
- **URL :** https://onrender.com
- **Design & Sécurité de connexion :** en-tête aligné à gauche avec logo officiel `SalemSys SOFTWARE & SAAS`, logo centré sur `Boîte privée SalemSys`, suppression des bulles d'autofill Chrome, icône œil (`👁️`/`🙈`) pour afficher/masquer le mot de passe et case à cocher `Remember me`.
- **Accès :** Administrateur global (`ADMIN_EMAIL` / `ADMIN_PASSWORD` sur Render, accès illimité permanent sur tous les logiciels) + accès isolé par logiciel (`SOFTWARE_ADMINS`).
- **Onglets séparés :** Toutes, Expert Automobile Algérie, FlexyCore (Télécoms & Grossistes), **⚡ Z-Scanner**.
- **Flux d'abonnement complet (`Sign Up` -> `/admin` -> Activation en 1 clic) :**
  - Les clients s'inscrivent via `📝 Sign Up` sur l'accueil `SalemSys` (`#contact`) en choisissant le logiciel, la période (`Mensuel` / `Annuel`), leur mot de passe et la preuve de virement BaridiMob/CCP.
  - Dans `/admin` -> onglet `⚡ Z-Scanner`, un clic sur **`✅ Vérifié & Activer Z-Scanner`** crée/prolonge automatiquement le compte dans `zscanner_accounts` (`ESSAI 15J` = 15 jours, `PRO 2000 DA/MOIS` = 30 jours, `PRO ANNUEL 20000 DA` = 365 jours) et passe la demande en **`Traitée`**.
  - Panneau de gestion directe (`/api/admin/z-scanner/accounts`) : `+30j (2 000 DA)`, `+1 An (20 000 DA)`, `📲 Autoriser Install` (activation/blocage de l'installation PWA), `🔓 Changer PC/Tél` (libération de l'empreinte appareil), `Suspendre` et `🗑️` (suppression).

## 3. Expert Automobile Algérie — SaaS en Ligne (/expert-auto & /demo-expert-auto)
- **Connexion client :** https://onrender.com (écran Sign In systématique : Identifiant + Mot de passe choisis à l'inscription sur SalemSys).
- **Démonstration interactive publique :** https://onrender.com (accessible en 1 clic sans compte).
- **Navigation exacte à 5 onglets :** Tableau de bord (5 compteurs + 20 derniers dossiers en lecture seule), Nouveau dossier, Dossiers (ouverture des dossiers existants), Coordonnées du cabinet, Guide d'utilisation.
- **Sécurité réglementaire :** suppression de dossiers strictement interdite côté serveur et interface (`Dossier protégé`).
- **Formats algériens :** immatriculation `12345-126-16` (5-3-2 chiffres), dates `jj/mm/aaaa`, 13 compagnies d'assurance DZ, 9 statuts de dossier, quantités entières (`0, 1, 2...`), anti-doublons photos + suppression par croix rouge ✕ + saisie libre du nombre de photos papier listing.
- **Calculs officiels DZ :**
  - Dommages : Fournitures HT, Main-d'œuvre HT, Peinture HT, Vétusté (%) sur pièces, Immobilisation (jours), TVA 19 % optionnelle, Montant global en toutes lettres en français.
  - Honoraires séparés : barème officiel DZ (`0..10 000 = 1 000 DA`, `10 001..50 000 = 1 550 DA`, `50 001..100 000 = 1 830 DA`, `100 001..250 000 = 2 700 DA`, `250 001..500 000 = 4 000 DA`, `500 001..750 000 = 5 250 DA`, `750 001..1 000 000 = 6 560 DA`, `> 1 000 000 = 7 450 DA`), déplacement (`0..40 km = 200 DA`, `> 40 km = KM × 10 DA`), photos (`40 DA / photo`), frais de dossier (`150 DA`).
- **Impression / Export PDF officiel 3 pages A4 :** Page 1 Rapport d'expertise complet + Observations + Cachet et Signature sur une seule page ; Page 2 Planche photographique avec noms de fichiers ; Page 3 Notes d'honoraire séparée.

## 4. Z-Scanner — Scanner OCR Cartes Idoom DZ (`v39 • IDOOM AUTO`)
- **URL :** https://onrender.com (Service Worker `zscanner-v39`, badge dynamique `{{APP_VERSION}} • IDOOM AUTO`, installation PWA verrouillée par défaut jusqu'à autorisation admin `allow_install`).
- **Mode Démo (`/z-scanner?demo=1`) vs Accès Abonné (`/z-scanner`) :**
  - **Démo publique :** accessible sans compte depuis l'accueil SalemSys, limitée à **3 cartes maximum** sans impression ni sauvegarde cloud.
  - **Accès complet :** réservé aux comptes activés par l'administrateur dans `/admin` (`/api/z-scanner/auth`), lié à **1 seul appareil (`device_id`) et adresse IP (`ip_addr`)**, fenêtre `Connexion Z-Scanner` avec œil (`👁️`/`🙈`), `Remember me` et bouton `🚪 Déconnexion` discret.
- **Tarification :** Essai gratuit 15 jours • Mensuel : **2 000 DA / mois** • Annuel : **20 000 DA / an** (2 mois offerts) • Administrateur SalemSys : accès illimité permanent (`👑 Admin (Illimité)`).
- **Moteur OCR & Anti-doublons :**
  - Détection automatique **Idoom 14 chiffres** (`4+4+4+2`) et **16 chiffres** (`4×4`) avec filtre anti-bruit `3×3`, triple confirmation, verrouillage bidirectionnel anti-troncature (`14 <-> 16 chiffres`), et blocage des mutations à 1–2 chiffres près.
  - **3 alertes sonores distinctes :** bip aigu en cascade (nouvelle carte validée), double bip grave-aigu anti-spam (carte déjà enregistrée), bip grave court (numéro non-Idoom ignoré).
  - **Chronomètre de session** affiché dans la barre d'état (`Terminé : X cartes lues en Y s !`).
- **Interface, Actions Unitaires, Vocal & Impression TPE :**
  - Mode **Caméra normale** et **Plein écran** avec liste **100 % transparente** sans cadre noir (hauteur plafonnée à `15vh` avec cadre vert et ligne laser visibles même avec 50+ cartes), éclairage écran sur PC / flash LED sur mobile.
  - **Boutons unitaires sur chaque carte avec infobulles instantanées au survol :** `📋` (`Copier ce numéro` avec confirmation `✅`), `🖨️` (`Imprimer ce numéro` — ticket 1 carte), `✕` (`Supprimer ce numéro` avec mise à jour immédiate de la liste et du total).
  - **Gestion des lots & Recherche vocale :** bouton `🆕 Nouveau lot` (démarre un nouveau ticket sans effacer l'historique sauvegardé dans `Tout voir`), bouton `🎙️ Vocal` (recherche et dictée vocale continue FR/AR avec commandes `"efface"` / `"corrige"` / `"tout effacer"`).
  - **Impression 1 page A4 & TPE 58/80 mm (Bluetooth ESC/POS) :** logo officiel SalemSys embarqué, date/heure en bleu en haut à droite, cartes groupées par montant avec quantité et prix unitaire, alignement vertical numéroté, mode `Auto-TPE` déclenché à l'arrêt du scan (`⏹ Arrêter`) + export `.txt`.

## 5. Prochaines Étapes Portefeuille SaaS
- **World-Bus (E-Commerce & Livraison 58 Wilayas) :** cible prioritaire suivante (gestion commandes COD, intégration transporteurs DZ Yalidine / ZR Express / Maystro, suivi retours et caisse).
- **Imo-Promotion (Promotion Immobilière) :** cible B2B suivante (suivi projets/lots, contrats de réservation, échéanciers et encaissements).