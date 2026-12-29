# PROJECT CONTEXT — SALEM-SYS (SAAS MULTI-APPLICATIONS ALGÉRIE)
Dernière mise à jour : 29 Décembre 2026
Développeur / Éditeur : SalemSys — Éditeur de logiciels métiers & plateformes SaaS (Birkhadem, Alger)
Dépôt GitHub : https://github.com
URL Production Render : https://onrender.com

## 1. APPLICATIONS EN LIGNE SUR LA PLATEFORME SALEM-SYS
1. **Portail & Admin SaaS** (/, /admin) : Catalogue multi-applications, gestion des abonnements, paiements BaridiMob / CCP / CIB, favicon officiel salemsys-logo.svg.
2. **FlexyCore** (/flexy) : Gestion des ventes de crédit téléphonique et caisse multi-opérateurs (Mobilis, Djezzy, Ooredoo).
3. **Expert Automobile Algérie** (/expert-auto) : Logiciel d'expertise automobile (estimation, vétusté, barèmes, PV PDF).
4. **Z-Scanner** (/z-scanner) : Numérisation et gestion des cartes Idoom.
5. **Salem-Sys Assistance Algérie** (/assistance, /assure, /chauffeur) — **NOUVEAU MODULE COMPLET** :
   - **Couverture** : 58 Wilayas d'Algérie (détection automatique de la wilaya par GPS) + 13 Compagnies d'assurance algériennes (SAA, CAAT, CAAR, CASH, CIAR, Alliance, Trust, GAM, Salama, GIG, AXA, Cardif, CNMA).
   - **Agences officielles** : Code / N° d'agence (1601, 1630, 1614, 1622...), adresse exacte, géocodage Nominatim et barème dynamique (orfait_urbain_da + 	arif_km_da).
   - **Cartographie Interactive 2D / 3D / Satellite** : MapLibre GL JS hébergé localement (maplibre-gl.css / maplibre-gl.js pour compatibilité CSP 'self'), routage routier réel OSRM (chemin le plus court), affichage des 3 repères (Agence gestionnaire + Véhicule Sinistré immobile + Camion/Grue le plus proche) et bouton Recentrer.
   - **Contrôle GPS Live Anti-Fraude** : Double tracé (itinéraire bleu prévu vs trace verte réellement parcourue par le chauffeur toutes les 5s), alerte arrêt suspect, bouton Démo Auto 1-clic et Guide & PDF explicatif.
   - **Stock Pièces National & Passerelle Expert Auto** : Catalogue ouvrable par catégorie (Carrosserie, Mécanique, Vitrage, Éclairage, Refroidissement), Bon de Prise en Charge PDF sur 1 page A4 à l'en-tête de l'agence et injection automatique des dossiers clôturés dans expert_auto_dossiers.

## 2. ARCHITECTURE TECHNIQUE & CONTRAINTES CRITIQUES
- **Backend** : Go (main.go, ssistance.go, expert_auto.go) avec //go:embed pour tous les assets HTML/CSS/JS/SVG.
- **Base de données** : PostgreSQL Neon (pooler PgBouncer : privilégier les requêtes SQL sans prepared statements cachés pour éviter l'erreur 26000).
- **Sécurité CSP (main.go)** : style-src 'self' 'unsafe-inline', connect-src 'self' + domaines OpenStreetMap / ArcGIS / OSRM / Nominatim, Permissions-Policy: geolocation=(self), camera=(self).