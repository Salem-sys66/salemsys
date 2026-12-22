# Contexte Complet — SalemSys & Logiciels SaaS (Sauvegarde du 23/12/2026)

## 1. Architecture Générale & Déploiement
- **Portail principal (`salem-sys`) :** `https://onrender.com` (Go + PostgreSQL Neon + fichiers HTML embarqués `//go:embed`).
- **FlexyCore (`flexy-core`) :** `https://onrender.com` (SaaS Télécoms & Grossistes, connecté via `FLEXYCORE_API_URL` et `FLEXYCORE_SYNC_SECRET`).
- **Base de données Neon PostgreSQL (`DATABASE_URL` sur Render) :** héberge les demandes clients (`salemsys_inquiries`), les comptes cabinets (`expert_auto_accounts`) et les dossiers sinistres sécurisés (`expert_auto_dossiers`).

## 2. Boîte Privée Administrateur (`/admin`)
- Accès global (`ADMIN_EMAIL` / `ADMIN_PASSWORD` sur Render) + accès isolé par logiciel (`SOFTWARE_ADMINS`).
- Onglets séparés : **Toutes**, **FlexyCore**, **Expert Automobile Algérie**, etc.
- Activation en 1 clic (`✅ Vérifié & Activer ...`) pour 1 mois (`monthly`) ou 1 an (`annual`), avec passage automatique de la demande sur `Traitée` (`resolved`).

## 3. Expert Automobile Algérie — SaaS en Ligne (`/expert-auto` & `/demo-expert-auto`)
- **Connexion client (`/expert-auto`) :** écran `Sign In` systématique (`Identifiant` + `Mot de passe` choisis à l'inscription sur SalemSys).
- **Démonstration interactive publique (`/demo-expert-auto`) :** accessible en 1 clic sans compte.
- **Navigation exacte à 5 onglets :** `🏠 Tableau de bord` (5 compteurs + 20 derniers dossiers en lecture seule), `➕ Nouveau dossier`, `📁 Dossiers` (ouverture des dossiers existants), `🏢 Coordonnées du cabinet`, `📘 Guide d'utilisation`.
- **Sécurité réglementaire :** suppression de dossiers strictement interdite côté serveur et interface (`🔒 Dossier protégé`).
- **Formats algériens :** immatriculation `12345-126-16` (5-3-2 chiffres), dates `jj/mm/aaaa`, 13 compagnies d'assurance DZ, 9 statuts de dossier, quantités entières (`0, 1, 2...`), anti-doublons photos + suppression par croix rouge `✕` + saisie libre du nombre de photos papier listing.
- **Calculs officiels DZ :**
  - Dommages : Fournitures HT, Main-d'œuvre HT, Peinture HT, Vétusté (%) sur pièces, Immobilisation (jours), TVA 19 % optionnelle, Montant global en toutes lettres en français.
  - Honoraires séparés : barème officiel DZ (`0..10 000` = `1 000 DA`, `10 001..50 000` = `1 550 DA`, `50 001..100 000` = `1 830 DA`, `100 001..250 000` = `2 700 DA`, `250 001..500 000` = `4 000 DA`, `500 001..750 000` = `5 250 DA`, `750 001..1 000 000` = `6 560 DA`, `> 1 000 000` = `7 450 DA`), déplacement (`0..40 km = 200 DA`, `> 40 km = KM × 10 DA`), photos (`40 DA / photo`), frais de dossier (`150 DA`).
- **Impression / Export PDF officiel 3 pages A4 :** Page 1 Rapport d'expertise complet + Observations + Cachet et Signature sur une seule page ; Page 2 Planche photographique avec noms de fichiers ; Page 3 Notes d'honoraire séparée.