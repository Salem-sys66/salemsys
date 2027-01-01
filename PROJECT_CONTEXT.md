# PROJECT CONTEXT — SALEMSYS & ASSISTANCE ALGÉRIE (VERSION PRODUCTION VALIDÉE)
Date de sauvegarde : 02 Janvier 2027
Répertoire local : C:\Users\salem\OneDrive\Desktop\salem-sys
Sauvegarde miroir : D:\salem-sys & D:\Sauvegardes_SalemSys\
URL Production : https://onrender.com

## 1. ARCHITECTURE & MODULES VALIDÉS
- **Portail Central (`index.html`)** : Suite SaaS SalemSys regroupant FlexyCore, Expert Automobile Algérie, Z-Scanner et Assistance Algérie.
- **Backend Go (`main.go`, `assistance.go`, `stabilite.go`)** :
  - Compilation propre (`go build -o salem-sys.exe .`), vérification complète des boucles `rows.Err()`.
  - Compatibilité Neon PostgreSQL PgBouncer (`prefer_simple_protocol=true`) et politiques RLS actives.
  - Protection anti-crash `safeHandler`, pool DB configuré et verrouillage SQL atomique.
- **Assistance Algérie (`assistance.html`, `assure.html`, `chauffeur.html`)** :
  - Hiérarchie Multi-Compagnies à 4 niveaux strictement isolés : `SUPER_ADMIN` -> `DIRECTION_GENERALE` -> `DIRECTION_REGIONALE` -> `AGENCE`.
  - Compteur KPI détaillé (`Plateau` / `Grue`), bandeau d'alerte SOS temps réel en haut d'écran, vidage automatique du formulaire assuré après dispatch et clôture.
  - Application Mobile Assuré (`/assure`) avec géolocalisation GPS et validation 10 chiffres.
  - Terminal Chauffeur PWA (`/chauffeur`) compact sur 1 colonne, envoi GPS live (5s), boutons d'itinéraire direct Google Maps (`/maps/dir/?api=1&destination=`), photos horodatées et clôture synchronisée.
  - Protection réseau 4G (timeout 10s + anti-double-clic) sur toutes les interfaces terrain.
- **Expert Automobile Algérie (`expert-auto.html`)** :
  - Connexion Super Admin (`EA-SUPERADMIN`) et isolation stricte des cabinets indépendants (`account_id`).
  - Synchronisation automatique et rattrapage des dossiers clôturés depuis Assistance Algérie.
  - Tableau de bord épuré (compteurs uniquement) + onglet Dossiers avec recherche par N° rapport, nom, plaque, date et pagination à 15 dossiers/page (`◀ Précédent` / `Suivant ▶`).

## 2. COMMANDES DE DÉMARRAGE & DÉPLOIEMENT
- Local : `$env:DATABASE_URL="postgres://postgres:MDP@localhost:5432/salem_sys?sslmode=disable"; .\salem-sys.exe`
- Production : `git add . && git commit -m "..." && git push` (déploiement automatique Render).