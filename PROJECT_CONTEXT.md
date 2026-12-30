# PROJECT CONTEXT — SALEM-SYS (SAAS MULTI-APPLICATIONS ALGÉRIE)
Version gelée : v1.0-STABLE-ASSISTANCE-DZ (31 Décembre 2026)
Éditeur : SalemSys — Éditeur de logiciels métiers & plateformes SaaS (Birkhadem, Alger)
Dépôt GitHub : https://github.com
URL Production Render : https://onrender.com

## 1. APPLICATIONS EN PRODUCTION
1. **Portail Central & Admin SaaS** (/, /admin) :
   - Vitrine multi-logiciels, souscription clients avec validation 1-clic dans /admin (4 onglets : Expert Auto, FlexyCore, Z-Scanner, Salem-Sys Assistance Algérie).
   - Authentification Super Admin centralisée (ADMIN_EMAIL / ADMIN_PASSWORD).
2. **Salem-Sys Assistance Algérie** (/assistance, /demo-assistance, /assure, /chauffeur) :
   - **Couverture Nationale** : 58 Wilayas (auto-détection GPS) + 13 Compagnies d'assurance algériennes (SAA, CAAT, CAAR, CASH, CIAR, Alliance, Trust, GAM, Salama, GIG, AXA, Cardif, CNMA).
   - **Hiérarchie 4 Niveaux & Isolation** : SUPER_ADMIN -> DIRECTION_GENERALE -> DIRECTION_REGIONALE (Secteurs : DR Alger Centre, DR Alger Ouest, DR Alger Est...) -> AGENCE N°.
   - **Cartographie 2D / 3D / Satellite** : MapLibre GL JS hébergé localement ('self'), routage routier réel OSRM le plus court, 3 repères synchronisés (Agence N° gestionnaire + Véhicule Sinistré + Camion/Grue le plus proche).
   - **Contrôle GPS Live Anti-Fraude & Passerelle Expert Auto** : Double tracé (itinéraire bleu prévu vs trace verte réellement parcourue), alerte arrêt suspect, Bon de Prise en Charge PDF A4 à l'en-tête de l'agence et injection automatique dans expert_auto_dossiers.
   - **Administration & Facturation** : Gestion des comptes clients (👥 Utilisateurs), Options & Barèmes sur mesure par compagnie (⚙️ Options Compagnies), Facturation avec Export Excel A4 Paysage en-tête bleu nuit Salem-Sys et volets figés (📊 Facturation), Guide PDF (📘 Guide & PDF) et Mode Démo isolé (/demo-assistance).
3. **Autres logiciels de la suite** : FlexyCore (/flexy), Expert Automobile Algérie (/expert-auto), Z-Scanner (/z-scanner).

## 2. PROCÉDURE DE GEL & RESTAURATION ANTI-BUG
- Un tag Git immuable 1.0-STABLE-ASSISTANCE-DZ est enregistré sur GitHub.
- En cas de besoin avant une démonstration : git checkout v1.0-STABLE-ASSISTANCE-DZ restaure instantanément cette version stable.
- Microservice autonome prêt dans D:\salemsys-assistance avec Health Check /api/assistance/healthz pour déploiement Zero-Downtime indépendant.