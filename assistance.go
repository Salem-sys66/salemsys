package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

//go:embed assistance.html
var assistanceAppHTML []byte

//go:embed assure.html
var assureAppHTML []byte

//go:embed maplibre-gl.css
var maplibreCSS []byte

//go:embed maplibre-gl.js
var maplibreJS []byte

//go:embed salemsys-logo.svg
var salemsysLogoSVG []byte

//go:embed chauffeur.html
var chauffeurAppHTML []byte

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return math.Round(R*c*100) / 100
}

func (a *application) ensureAssistanceTables(ctx context.Context) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS assistance_users (id TEXT PRIMARY KEY, email TEXT UNIQUE NOT NULL, password TEXT NOT NULL, nom TEXT NOT NULL, role TEXT NOT NULL, compagnie_id TEXT NOT NULL DEFAULT '', secteur TEXT NOT NULL DEFAULT '', agence_id TEXT NOT NULL DEFAULT '')`, `CREATE TABLE IF NOT EXISTS compagnies_assurance (
id TEXT PRIMARY KEY,
code TEXT NOT NULL,
nom TEXT NOT NULL,
forfait_urbain_da BIGINT NOT NULL DEFAULT 3500,
tarif_km_da BIGINT NOT NULL DEFAULT 150
)`,
		`CREATE TABLE IF NOT EXISTS agences_assurance (
id TEXT PRIMARY KEY,
compagnie_id TEXT NOT NULL DEFAULT 'COMP-SAA',
compagnie TEXT NOT NULL,
code_agence TEXT NOT NULL DEFAULT '1601',
nom_agence TEXT NOT NULL,
adresse TEXT NOT NULL DEFAULT '',
wilaya TEXT NOT NULL DEFAULT '16 - Alger',
commune TEXT NOT NULL,
lat DOUBLE PRECISION NOT NULL,
lng DOUBLE PRECISION NOT NULL
)`,
		`CREATE TABLE IF NOT EXISTS depanneurs (
id TEXT PRIMARY KEY,
nom_chauffeur TEXT NOT NULL,
telephone TEXT NOT NULL,
matricule TEXT NOT NULL,
wilaya TEXT NOT NULL DEFAULT '16 - Alger',
gabarit TEXT NOT NULL DEFAULT 'Plateau',
statut TEXT NOT NULL DEFAULT 'LIBRE',
lat DOUBLE PRECISION NOT NULL,
lng DOUBLE PRECISION NOT NULL,
updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
		`CREATE TABLE IF NOT EXISTS partenaires_auto (
id TEXT PRIMARY KEY,
nom TEXT NOT NULL,
type_partenaire TEXT NOT NULL,
wilaya TEXT NOT NULL DEFAULT '16 - Alger',
commune TEXT NOT NULL,
telephone TEXT NOT NULL,
lat DOUBLE PRECISION NOT NULL,
lng DOUBLE PRECISION NOT NULL
)`,
		`CREATE TABLE IF NOT EXISTS stock_pieces (
id TEXT PRIMARY KEY,
partenaire_id TEXT NOT NULL,
categorie TEXT NOT NULL DEFAULT 'Carrosserie',
reference TEXT NOT NULL,
designation TEXT NOT NULL,
vehicule TEXT NOT NULL,
prix_da BIGINT NOT NULL DEFAULT 0,
quantite INT NOT NULL DEFAULT 0
)`,
		`CREATE TABLE IF NOT EXISTS interventions (
id TEXT PRIMARY KEY,
code_mission TEXT NOT NULL,
compagnie_id TEXT NOT NULL DEFAULT 'COMP-SAA',
agence_id TEXT NOT NULL DEFAULT 'AG-SAA-DRARIA',
wilaya TEXT NOT NULL DEFAULT '16 - Alger',
assure_nom TEXT NOT NULL,
assure_tel TEXT NOT NULL,
matricule_vehicule TEXT NOT NULL,
vehicule_modele TEXT NOT NULL,
type_sinistre TEXT NOT NULL,
gabarit_requis TEXT NOT NULL DEFAULT 'Plateau',
piece_demandee TEXT NOT NULL DEFAULT '',
sinistre_lat DOUBLE PRECISION NOT NULL,
sinistre_lng DOUBLE PRECISION NOT NULL,
depanneur_id TEXT NOT NULL DEFAULT '',
partenaire_id TEXT NOT NULL DEFAULT '',
distance_km DOUBLE PRECISION NOT NULL DEFAULT 0,
forfait_base BIGINT NOT NULL DEFAULT 3500,
cout_km BIGINT NOT NULL DEFAULT 0,
cout_piece BIGINT NOT NULL DEFAULT 0,
total_da BIGINT NOT NULL DEFAULT 3500,
statut TEXT NOT NULL DEFAULT 'EN_COURS',
trace_gps_json TEXT NOT NULL DEFAULT '[]',
photos_avant_json TEXT NOT NULL DEFAULT '[]',
photos_apres_json TEXT NOT NULL DEFAULT '[]',
expert_synced BOOLEAN NOT NULL DEFAULT FALSE,
created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
		"ALTER TABLE compagnies_assurance ADD COLUMN IF NOT EXISTS options_json TEXT NOT NULL DEFAULT '{}'",
		"ALTER TABLE agences_assurance ADD COLUMN IF NOT EXISTS compagnie_id TEXT NOT NULL DEFAULT 'COMP-SAA'",
		"INSERT INTO compagnies_assurance (id, code, nom, forfait_urbain_da, tarif_km_da) VALUES ('COMP-SAA','SAA','SAA (Société Algérienne des Assurances)',3500,150),('COMP-CAAT','CAAT','CAAT (Compagnie Algérienne des Assurances)',3500,150),('COMP-CAAR','CAAR','CAAR Assurances',3500,150),('COMP-CASH','CASH','CASH Assurances',3700,160),('COMP-CIAR','CIAR','CIAR Assurances',3800,160),('COMP-ALLIANCE','ALLIANCE','Alliance Assurances',3600,155),('COMP-TRUST','TRUST','Trust Algeria Assurances',3700,155),('COMP-GAM','GAM','GAM Assurances',3600,155),('COMP-SALAMA','SALAMA','Salama Assurances Algérie',3600,155),('COMP-GIG','GIG','GIG Algeria (ex-2A)',3750,160),('COMP-AXA','AXA','AXA Assurances Algérie Dommages',3800,160),('COMP-CARDIF','CARDIF','Cardif El Djazaïr',3700,155),('COMP-CNMA','CNMA','CNMA Assurances',3500,150) ON CONFLICT (id) DO NOTHING",
		"ALTER TABLE agences_assurance ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE agences_assurance ADD COLUMN IF NOT EXISTS code_agence TEXT NOT NULL DEFAULT '1601'",
		"ALTER TABLE agences_assurance ADD COLUMN IF NOT EXISTS adresse TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE agences_assurance ADD COLUMN IF NOT EXISTS secteur TEXT NOT NULL DEFAULT 'DR Alger Centre'", "UPDATE agences_assurance SET secteur = 'DR Alger Ouest' WHERE commune IN ('Birkhadem','Draria','Cheraga','El Biar','Hydra')", "UPDATE agences_assurance SET secteur = 'DR Alger Est' WHERE commune IN ('Bab Ezzouar','Dar El Beida','Rouiba','Kouba')", "INSERT INTO agences_assurance (id, compagnie_id, compagnie, code_agence, nom_agence, adresse, secteur, wilaya, commune, lat, lng) VALUES ('AG-SAA-BEO', 'COMP-SAA', 'SAA', '1603', 'Agence N° 1603 — SAA Alger Centre', '22 Boulevard Amirouche, Alger Centre', 'DR Alger Centre', '16 - Alger', 'Alger Centre', 36.7715, 3.0585), ('AG-SAA-BEZ', 'COMP-SAA', 'SAA', '1642', 'Agence N° 1642 — SAA Bab Ezzouar', 'Quartier des Affaires, Bab Ezzouar, Alger', 'DR Alger Est', '16 - Alger', 'Bab Ezzouar', 36.7220, 3.1820), ('AG-CIAR-KOUBA', 'COMP-CIAR', 'CIAR', '1619', 'Agence N° 1619 — CIAR Kouba', '18 Rue des Frères Abdeslam, Kouba, Alger', 'DR Alger Est', '16 - Alger', 'Kouba', 36.7280, 3.0850) ON CONFLICT (id) DO NOTHING", "INSERT INTO agences_assurance (id, compagnie_id, compagnie, code_agence, nom_agence, adresse, secteur, wilaya, commune, lat, lng) VALUES ('AG-CAAR-1605', 'COMP-CAAR', 'CAAR', '1605', 'Agence N° 1605 — CAAR Didouche Mourad', '48 Rue Didouche Mourad, Alger Centre', 'DR Alger Centre', '16 - Alger', 'Alger Centre', 36.7685, 3.0510), ('AG-CAAT-1608', 'COMP-CAAT', 'CAAT', '1608', 'Agence N° 1608 — CAAT Ben Aknoun', 'Route des Deux Bassins, Ben Aknoun, Alger', 'DR Alger Ouest', '16 - Alger', 'Ben Aknoun', 36.7590, 3.0120), ('AG-CASH-1611', 'COMP-CASH', 'CASH', '1611', 'Agence N° 1611 — CASH Dely Ibrahim', '10 Bois des Cars, Dely Ibrahim, Alger', 'DR Alger Ouest', '16 - Alger', 'Dely Ibrahim', 36.7540, 2.9820), ('AG-TRUST-1618', 'COMP-TRUST', 'TRUST', '1618', 'Agence N° 1618 — Trust Kouba', '15 Rue des Frères Abdeslam, Kouba, Alger', 'DR Alger Est', '16 - Alger', 'Kouba', 36.7280, 3.0850), ('AG-GAM-1620', 'COMP-GAM', 'GAM', '1620', 'Agence N° 1620 — GAM Cheraga', 'Route de Ouled Fayet, Cheraga, Alger', 'DR Alger Ouest', '16 - Alger', 'Cheraga', 36.7675, 2.9590), ('AG-SALAMA-1624', 'COMP-SALAMA', 'SALAMA', '1624', 'Agence N° 1624 — Salama Hussein Dey', 'Boulevard Tripoli, Hussein Dey, Alger', 'DR Alger Est', '16 - Alger', 'Hussein Dey', 36.7430, 3.0950), ('AG-GIG-1625', 'COMP-GIG', 'GIG', '1625', 'Agence N° 1625 — GIG Sidi Yahia', 'Chemin Sidi Yahia, Hydra, Alger', 'DR Alger Ouest', '16 - Alger', 'Hydra', 36.7455, 3.0340), ('AG-AXA-1628', 'COMP-AXA', 'AXA', '1628', 'Agence N° 1628 — AXA El Mouradia', 'Boulevard des Martyrs, El Mouradia, Alger', 'DR Alger Centre', '16 - Alger', 'El Mouradia', 36.7490, 3.0470), ('AG-CARDIF-1632', 'COMP-CARDIF', 'CARDIF', '1632', 'Agence N° 1632 — Cardif Bab Ezzouar', 'Tour Business Center, Bab Ezzouar, Alger', 'DR Alger Est', '16 - Alger', 'Bab Ezzouar', 36.7210, 3.1850), ('AG-CNMA-1636', 'COMP-CNMA', 'CNMA', '1636', 'Agence N° 1636 — CNMA Birtouta', 'Centre Ville, Birtouta, Alger', 'DR Alger Ouest', '16 - Alger', 'Birtouta', 36.6460, 3.0010) ON CONFLICT (id) DO NOTHING",
		"ALTER TABLE depanneurs ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE partenaires_auto ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE stock_pieces ADD COLUMN IF NOT EXISTS categorie TEXT NOT NULL DEFAULT 'Carrosserie'",
		"ALTER TABLE interventions ADD COLUMN IF NOT EXISTS compagnie_id TEXT NOT NULL DEFAULT 'COMP-SAA'",
		"ALTER TABLE interventions ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE interventions ADD COLUMN IF NOT EXISTS trace_gps_json TEXT NOT NULL DEFAULT '[]'",
		"ALTER TABLE assistance_users ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE assistance_users FORCE ROW LEVEL SECURITY",
		"ALTER TABLE agences_assurance ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE agences_assurance FORCE ROW LEVEL SECURITY",
		"ALTER TABLE interventions ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE interventions FORCE ROW LEVEL SECURITY",
		"DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'assistance_users' AND policyname = 'rls_assur_users') THEN CREATE POLICY rls_assur_users ON assistance_users USING (true) WITH CHECK (true); END IF; END $$",
		"DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'agences_assurance' AND policyname = 'rls_assur_agences') THEN CREATE POLICY rls_assur_agences ON agences_assurance USING (true) WITH CHECK (true); END IF; END $$",
		"DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'interventions' AND policyname = 'rls_assur_interventions') THEN CREATE POLICY rls_assur_interventions ON interventions USING (true) WITH CHECK (true); END IF; END $$",
		"ALTER TABLE sos_assures ADD COLUMN IF NOT EXISTS agence_id TEXT DEFAULT ''; CREATE TABLE IF NOT EXISTS sos_assures (id TEXT PRIMARY KEY, agence_id TEXT DEFAULT '', assure_nom TEXT, assure_tel TEXT, matricule TEXT, modele TEXT, type_sinistre TEXT, gabarit TEXT, lat DOUBLE PRECISION, lng DOUBLE PRECISION, statut TEXT DEFAULT 'EN_ATTENTE', created_at TIMESTAMPTZ DEFAULT NOW())",
	}
	for _, q := range queries {
		if _, err := a.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}

	_, _ = a.db.ExecContext(ctx, `INSERT INTO assistance_users (id, email, password, nom, role, compagnie_id, secteur, agence_id) VALUES ('USR-ZAKARIA','zakaria.salem@salemsys.dz','TonMotDePasse2026','Zakaria Salem (Super Admin)','SUPER_ADMIN','','','') ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, password = EXCLUDED.password`)
	var cntUsr int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assistance_users`).Scan(&cntUsr); err == nil && cntUsr == 0 {
		_, _ = a.db.ExecContext(ctx, `INSERT INTO assistance_users (id, email, password, nom, role, compagnie_id, secteur, agence_id) VALUES ('USR-SA','admin@salemsys.dz','admin123','SalemSys Super Admin','SUPER_ADMIN','','',''),('USR-DG-CIAR','dg@ciar.dz','ciar123','Direction Générale CIAR','DIRECTION_GENERALE','COMP-CIAR','',''),('USR-DG-SAA','dg@saa.dz','saa123','Direction Générale SAA','DIRECTION_GENERALE','COMP-SAA','',''),('USR-DR-SAA-O','dr.ouest@saa.dz','saa123','DR Alger Ouest — SAA','DIRECTION_REGIONALE','COMP-SAA','DR Alger Ouest',''),('USR-AG-1630','ag1630@saa.dz','saa123','Agence N° 1630 — SAA Birkhadem','AGENCE','COMP-SAA','DR Alger Ouest','AG-SAA-BIRKHADEM'),('USR-AG-1601','ag1601@ciar.dz','ciar123','Agence N° 1601 — CIAR El Biar','AGENCE','COMP-CIAR','DR Alger Ouest','AG-CIAR-ELBIAR') ON CONFLICT (id) DO NOTHING`)
	}
	_, _ = a.db.ExecContext(ctx, `INSERT INTO expert_auto_dossiers (id, account_id, claim_no, insurer, plate, vehicle, total_brut, total_net, payload_json)
SELECT 'EA-' || i.id, COALESCE((SELECT id FROM expert_auto_accounts ORDER BY CASE WHEN id='EA-SUPERADMIN' THEN 1 ELSE 0 END LIMIT 1), 'EA-SUPERADMIN'),
i.code, COALESCE(c.nom, i.compagnie_id), i.matricule, i.modele, i.total_da, i.total_da,
json_build_object('fields', json_build_object('f_caseNo', i.code, 'f_status', 'Nouveau', 'f_insured', i.assure_nom, 'f_plate', i.matricule, 'f_brand', i.modele, 'f_place', i.wilaya, 'f_insurer', COALESCE(c.nom, i.compagnie_id), 'f_obs', 'Importé depuis Assistance Algérie'))::text
FROM interventions i LEFT JOIN compagnies_assurance c ON c.id = i.compagnie_id
WHERE i.statut = 'TERMINEE' ON CONFLICT (id) DO NOTHING`)
	var cntComp int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM compagnies_assurance`).Scan(&cntComp); err == nil && cntComp < 13 {
		compSeeds := []string{
			`INSERT INTO compagnies_assurance (id, code, nom, forfait_urbain_da, tarif_km_da) VALUES
('COMP-CIAR', 'CIAR', 'CIAR Assurances', 3800, 160),
('COMP-SAA', 'SAA', 'SAA (Société Algérienne des Assurances)', 3500, 150),
('COMP-ALLIANCE', 'ALLIANCE', 'Alliance Assurances', 3600, 155),
('COMP-CAAR', 'CAAR', 'CAAR Assurances', 3500, 150),
('COMP-TRUST', 'TRUST', 'Trust Algeria Assurances', 3700, 155),
('COMP-GIG', 'GIG', 'GIG Algeria', 3750, 160)`,
			`INSERT INTO agences_assurance (id, compagnie_id, compagnie, code_agence, nom_agence, adresse, wilaya, commune, lat, lng) VALUES
('AG-CIAR-ELBIAR', 'COMP-CIAR', 'CIAR', '1601', 'Agence N° 1601 — CIAR El Biar', '14 Boulevard Mohamed V, El Biar, Alger', '16 - Alger', 'El Biar', 36.7667, 3.0333),
('AG-SAA-BIRKHADEM', 'COMP-SAA', 'SAA', '1630', 'Agence N° 1630 — SAA Birkhadem', 'Rue des Frères Bouadou, Centre Birkhadem, Alger', '16 - Alger', 'Birkhadem', 36.7150, 3.0500),
('AG-SAA-DRARIA', 'COMP-SAA', 'SAA', '1614', 'Agence N° 1614 — SAA Draria', 'Route Nationale N° 36, Draria, Alger', '16 - Alger', 'Draria', 36.7155, 3.0010),
('AG-ALL-HYDRA', 'COMP-ALLIANCE', 'ALLIANCE', '1622', 'Agence N° 1622 — Alliance Hydra', '28 Rue Yahia Mazouni, Hydra, Alger', '16 - Alger', 'Hydra', 36.7465, 3.0395),
('AG-CAAR-ALGER', 'COMP-CAAR', 'CAAR', '1605', 'Agence N° 1605 — CAAR Alger Centre', '48 Rue Didouche Mourad, Alger Centre', '16 - Alger', 'Alger Centre', 36.7680, 3.0510),
			('AG-TRUST-ALGER', 'COMP-TRUST', 'TRUST', '1618', 'Agence N° 1618 — Trust Kouba', '15 Rue des Frères Abdeslam, Kouba, Alger', '16 - Alger', 'Kouba', 36.7280, 3.0850),
			('AG-GIG-ALGER', 'COMP-GIG', 'GIG', '1625', 'Agence N° 1625 — GIG Cheraga', 'Route de Ouled Fayet, Cheraga, Alger', '16 - Alger', 'Cheraga', 36.7675, 2.9590),
			('AG-CAAR-ORAN', 'COMP-CAAR', 'CAAR', '3102', 'Agence N° 3102 — CAAR Oran', '12 Boulevard de la Soummam, Oran', '31 - Oran', 'Oran Centre', 35.6971, -0.6308),
('AG-TRUST-CST', 'COMP-TRUST', 'TRUST', '2504', 'Agence N° 2504 — Trust Constantine', 'Avenue Aouati Mostefa, Constantine', '25 - Constantine', 'Constantine', 36.3650, 6.6147)`,
		}
		for _, s := range compSeeds {
			_, _ = a.db.ExecContext(ctx, s)
		}
	}

	var cnt int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM depanneurs`).Scan(&cnt); err == nil && cnt == 0 {
		seeds := []string{
			`INSERT INTO depanneurs (id, nom_chauffeur, telephone, matricule, wilaya, gabarit, statut, lat, lng) VALUES
('DEP-16-01', 'Karim Benali', '0550 12 34 56', '114829-116-16', '16 - Alger', 'Plateau', 'LIBRE', 36.7580, 3.0380),
('DEP-16-02', 'Sofiane Khelifi', '0770 88 22 11', '075320-115-16', '16 - Alger', 'Grue', 'LIBRE', 36.7250, 3.0450),
('DEP-31-01', 'Mourad Belkacem', '0661 33 44 55', '084210-118-31', '31 - Oran', 'Plateau', 'LIBRE', 35.6971, -0.6308),
('DEP-25-01', 'Hichem Boudiaf', '0554 77 88 99', '091120-117-25', '25 - Constantine', 'Plateau', 'LIBRE', 36.3650, 6.6147),
('DEP-19-01', 'Adel Zerrouki', '0772 19 28 37', '102345-120-19', '19 - Sétif', 'Grue', 'LIBRE', 36.1898, 5.4108),
('DEP-23-01', 'Nabil Hamdi', '0662 91 82 73', '065432-116-23', '23 - Annaba', 'Plateau', 'LIBRE', 36.9000, 7.7667)`,
			`INSERT INTO partenaires_auto (id, nom, type_partenaire, wilaya, commune, telephone, lat, lng) VALUES
('PART-16-01', 'Centre Multi-Pièces & Vitrage El Biar', 'Garage & Pièces', '16 - Alger', 'El Biar', '023 45 12 10', 36.7640, 3.0365),
('PART-16-02', 'Carrosserie & Mécanique Birkhadem', 'Garage Agréé', '16 - Alger', 'Birkhadem', '023 54 88 44', 36.7180, 3.0520),
('PART-31-01', 'Oran Auto Pièces & Vitrage Es-Sénia', 'Magasin & Garage', '31 - Oran', 'Es-Sénia', '041 51 22 33', 35.6500, -0.6167),
('PART-25-01', 'Est Pièces Auto & Carrosserie', 'Garage & Pièces', '25 - Constantine', 'El Khroub', '031 96 44 12', 36.2633, 6.6936),
('PART-19-01', 'Hauts-Plateaux Auto Service', 'Garage Agréé', '19 - Sétif', 'Sétif Centre', '036 84 11 22', 36.1910, 5.4080)`,
			`INSERT INTO stock_pieces (id, partenaire_id, categorie, reference, designation, vehicule, prix_da, quantite) VALUES
('STK-01', 'PART-16-01', 'Vitrage', 'PB-CLIO4', 'Pare-brise avant Clio 4', 'Renault Clio 4', 18500, 5),
('STK-02', 'PART-16-01', 'Carrosserie', 'PC-CLIO4', 'Pare-chocs avant complet Clio 4', 'Renault Clio 4', 24000, 4),
('STK-03', 'PART-16-02', 'Éclairage', 'OPT-SYMB', 'Optique phare avant droit Symbol', 'Renault Symbol', 13500, 6),
('STK-04', 'PART-16-02', 'Refroidissement', 'RAD-GOLF7', 'Radiateur moteur eau Golf 7', 'Volkswagen Golf 7', 29000, 3),
('STK-05', 'PART-31-01', 'Carrosserie', 'AILE-208', 'Aile avant gauche Peugeot 208', 'Peugeot 208', 16500, 4),
('STK-06', 'PART-31-01', 'Vitrage', 'PB-GOLF7', 'Pare-brise acoustique Golf 7', 'Volkswagen Golf 7', 26000, 3),
('STK-07', 'PART-25-01', 'Mécanique', 'TRI-IBIZA', 'Triangle suspension avant Ibiza', 'Seat Ibiza', 11000, 7),
('STK-08', 'PART-19-01', 'Carrosserie', 'CAP-STEP', 'Capot moteur Dacia Sandero Stepway', 'Dacia Stepway', 32000, 2)`,
		}
		for _, s := range seeds {
			_, _ = a.db.ExecContext(ctx, s)
		}
	}
	return nil
}

func (a *application) registerAssistanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/assistance", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(assistanceAppHTML)
	})
	mux.HandleFunc("/demo-assistance", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(assistanceAppHTML)
	})
	mux.HandleFunc("/assure", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(assureAppHTML)
	})
	mux.HandleFunc("/maplibre-gl.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(maplibreCSS)
	})
	mux.HandleFunc("/maplibre-gl.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(maplibreJS)
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write(salemsysLogoSVG)
	})
	mux.HandleFunc("/chauffeur", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(chauffeurAppHTML)
	})

	mux.HandleFunc("/api/assistance/login", a.handleAssistanceLogin)
	mux.HandleFunc("/api/assistance/logout", a.handleAssistanceLogout)
	mux.HandleFunc("/api/assistance/me", a.handleAssistanceMe)
	mux.HandleFunc("/api/assistance/users", a.handleAssistanceUsers)
	mux.HandleFunc("/api/assistance/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "service": "salemsys-assistance"})
	})
	mux.HandleFunc("/api/assistance/company-options", a.handleAssistanceCompanyOptions)
	mux.HandleFunc("/api/assistance/etat-flotte", a.handleAssistanceEtatFlotte)
	mux.HandleFunc("/api/assistance/dispatch", a.handleAssistanceDispatch)
	mux.HandleFunc("/api/assistance/maj-gps", a.handleAssistanceMajGPS)
	mux.HandleFunc("/api/assistance/photos", a.handleAssistancePhotos)
	mux.HandleFunc("/api/assistance/cloturer", a.handleAssistanceCloturer)
	mux.HandleFunc("/api/assistance/reset-flotte", func(w http.ResponseWriter, r *http.Request) {
		_, _ = a.db.ExecContext(r.Context(), `UPDATE depanneurs SET statut = 'LIBRE'`)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/assistance/agence", a.handleAssistanceAddAgence)
	mux.HandleFunc("/api/assistance/import-agences", a.handleAssistanceImportAgences)
	mux.HandleFunc("/api/assistance/depanneur", a.handleAssistanceAddDepanneur)
	mux.HandleFunc("/api/assistance/partenaire", a.handleAssistanceAddPartenaire)
	mux.HandleFunc("/api/assistance/stock", a.handleAssistanceAddStock)
	mux.HandleFunc("/api/assistance/sos-assure", a.handleAssistanceSOS)
}

func (a *application) handleAssistanceEtatFlotte(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := a.ensureAssistanceTables(ctx); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	uRole, uComp, uSec, uAg := a.getAssistanceSession(r)
	compFilter := uComp
	if uRole == "" || uRole == "SUPER_ADMIN" {
		compFilter = strings.TrimSpace(r.URL.Query().Get("compagnie_id"))
	}

	type Comp struct {
		ID, Code, Nom, OptionsJSON string
		ForfaitUrbain, TarifKm     int64
	}
	var comps []Comp
	rc, err := a.db.QueryContext(ctx, `SELECT id, code, nom, COALESCE(options_json,'{}'), forfait_urbain_da, tarif_km_da FROM compagnies_assurance ORDER BY code`)
	if err == nil {
		defer rc.Close()
		for rc.Next() {
			var c Comp
			if rc.Scan(&c.ID, &c.Code, &c.Nom, &c.OptionsJSON, &c.ForfaitUrbain, &c.TarifKm) == nil {
				comps = append(comps, c)
			}
		}
	}

	type Agence struct {
		ID, CompagnieID, Compagnie, CodeAgence, NomAgence, Adresse, Secteur, Wilaya, Commune string
		Lat, Lng                                                                             float64
	}
	var agences []Agence
	qAg := "SELECT id, compagnie_id, compagnie, code_agence, nom_agence, adresse, COALESCE(secteur,'DR Alger Centre'), wilaya, commune, lat, lng FROM agences_assurance"
	if uRole == "DIRECTION_GENERALE" && uComp != "" {
		qAg += fmt.Sprintf(" WHERE compagnie_id = '%s'", uComp)
	} else if uRole == "DIRECTION_REGIONALE" && uComp != "" {
		qAg += fmt.Sprintf(" WHERE compagnie_id = '%s' AND secteur = '%s'", uComp, uSec)
	} else if uRole == "AGENCE" && uAg != "" {
		qAg += fmt.Sprintf(" WHERE id = '%s'", uAg)
	}
	qAg += " ORDER BY compagnie, code_agence"
	ra, err := a.db.QueryContext(ctx, qAg)
	if err == nil {
		defer ra.Close()
		for ra.Next() {
			var ag Agence
			if ra.Scan(&ag.ID, &ag.CompagnieID, &ag.Compagnie, &ag.CodeAgence, &ag.NomAgence, &ag.Adresse, &ag.Secteur, &ag.Wilaya, &ag.Commune, &ag.Lat, &ag.Lng) == nil {
				agences = append(agences, ag)
			}
		}
	}

	type Dep struct {
		ID, Nom, Tel, Matricule, Wilaya, Gabarit, Statut string
		Lat, Lng                                         float64
		UpdatedAt                                        string
	}
	var deps []Dep
	rows, err := a.db.QueryContext(ctx, `SELECT id, nom_chauffeur, telephone, matricule, wilaya, gabarit, statut, lat, lng, TO_CHAR(updated_at, 'HH24:MI:SS') FROM depanneurs ORDER BY wilaya, id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var d Dep
			if rows.Scan(&d.ID, &d.Nom, &d.Tel, &d.Matricule, &d.Wilaya, &d.Gabarit, &d.Statut, &d.Lat, &d.Lng, &d.UpdatedAt) == nil {
				deps = append(deps, d)
			}
		}
	}

	type Part struct {
		ID, Nom, Type, Wilaya, Commune, Tel string
		Lat, Lng                            float64
	}
	var parts []Part
	r2, err := a.db.QueryContext(ctx, `SELECT id, nom, type_partenaire, wilaya, commune, telephone, lat, lng FROM partenaires_auto ORDER BY wilaya, id`)
	if err == nil {
		defer r2.Close()
		for r2.Next() {
			var p Part
			if r2.Scan(&p.ID, &p.Nom, &p.Type, &p.Wilaya, &p.Commune, &p.Tel, &p.Lat, &p.Lng) == nil {
				parts = append(parts, p)
			}
		}
	}

	type Stock struct {
		ID, PartenaireID, Categorie, Ref, Designation, Vehicule string
		PrixDA                                                  int64
		Quantite                                                int
	}
	var stocks []Stock
	r3, err := a.db.QueryContext(ctx, `SELECT id, partenaire_id, categorie, reference, designation, vehicule, prix_da, quantite FROM stock_pieces ORDER BY categorie, designation`)
	if err == nil {
		defer r3.Close()
		for r3.Next() {
			var s Stock
			if r3.Scan(&s.ID, &s.PartenaireID, &s.Categorie, &s.Ref, &s.Designation, &s.Vehicule, &s.PrixDA, &s.Quantite) == nil {
				stocks = append(stocks, s)
			}
		}
	}

	type Interv struct {
		ID, Code, CompagnieID, AgenceID, Wilaya, AssureNom, AssureTel, Matricule, Modele, TypeSinistre, Gabarit, Piece string
		Lat, Lng, DistanceKm                                                                                           float64
		DepanneurID, PartenaireID, Statut, TraceGPS                                                                    string
		ForfaitBase, CoutKm, CoutPiece, TotalDA                                                                        int64
		ExpertSynced                                                                                                   bool
	}
	var intervs []Interv
	qInterv := `SELECT id, code_mission, compagnie_id, agence_id, wilaya, assure_nom, assure_tel, matricule_vehicule, vehicule_modele, type_sinistre, gabarit_requis, piece_demandee, sinistre_lat, sinistre_lng, depanneur_id, partenaire_id, distance_km, forfait_base, cout_km, cout_piece, total_da, statut, trace_gps_json, expert_synced FROM interventions`
	var args []any
	if uRole == "DIRECTION_GENERALE" && uComp != "" {
		qInterv += fmt.Sprintf(" WHERE compagnie_id = '%s'", uComp)
	} else if uRole == "DIRECTION_REGIONALE" && uComp != "" {
		qInterv += fmt.Sprintf(" WHERE compagnie_id = '%s' AND agence_id IN (SELECT id FROM agences_assurance WHERE secteur = '%s')", uComp, uSec)
	} else if uRole == "AGENCE" && uAg != "" {
		qInterv += fmt.Sprintf(" WHERE agence_id = '%s'", uAg)
	} else if compFilter != "" && compFilter != "SUPER_ADMIN" {
		qInterv += ` WHERE compagnie_id = $1`
		args = append(args, compFilter)
	}
	qInterv += ` ORDER BY created_at DESC LIMIT 50`

	r4, err := a.db.QueryContext(ctx, qInterv, args...)
	if err == nil {
		defer r4.Close()
		for r4.Next() {
			var iv Interv
			if r4.Scan(&iv.ID, &iv.Code, &iv.CompagnieID, &iv.AgenceID, &iv.Wilaya, &iv.AssureNom, &iv.AssureTel, &iv.Matricule, &iv.Modele, &iv.TypeSinistre, &iv.Gabarit, &iv.Piece, &iv.Lat, &iv.Lng, &iv.DepanneurID, &iv.PartenaireID, &iv.DistanceKm, &iv.ForfaitBase, &iv.CoutKm, &iv.CoutPiece, &iv.TotalDA, &iv.Statut, &iv.TraceGPS, &iv.ExpertSynced) == nil {
				intervs = append(intervs, iv)
			}
		}
	}

	writeJSON(w, 200, map[string]any{
		"compagnies":    comps,
		"agences":       agences,
		"depanneurs":    deps,
		"partenaires":   parts,
		"stocks":        stocks,
		"interventions": intervs,
	})
}

func (a *application) handleAssistanceDispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	ctx := r.Context()
	_ = a.ensureAssistanceTables(ctx)

	var req struct {
		CompagnieID  string  `json:"compagnie_id"`
		AgenceID     string  `json:"agence_id"`
		Wilaya       string  `json:"wilaya"`
		AssureNom    string  `json:"assure_nom"`
		AssureTel    string  `json:"assure_tel"`
		Matricule    string  `json:"matricule"`
		Modele       string  `json:"modele"`
		TypeSinistre string  `json:"type_sinistre"`
		Gabarit      string  `json:"gabarit"`
		Piece        string  `json:"piece"`
		Lat          float64 `json:"lat"`
		Lng          float64 `json:"lng"`
		RouteKm      float64 `json:"route_km"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Données invalides"})
		return
	}
	if req.Gabarit == "" {
		req.Gabarit = "Plateau"
	}
	if req.Wilaya == "" {
		req.Wilaya = "16 - Alger"
	}
	if req.CompagnieID == "" || req.CompagnieID == "SUPER_ADMIN" {
		req.CompagnieID = "COMP-CIAR"
	}
	if req.AgenceID == "" {
		req.AgenceID = "AG-CIAR-ELBIAR"
	}

	var forfaitBase int64 = 3500
	var tarifKm int64 = 150
	var compCode string = "ASSUR"
	_ = a.db.QueryRowContext(ctx, `SELECT code, forfait_urbain_da, tarif_km_da FROM compagnies_assurance WHERE id = $1`, req.CompagnieID).Scan(&compCode, &forfaitBase, &tarifKm)

	rows, err := a.db.QueryContext(ctx, fmt.Sprintf("SELECT id, lat, lng FROM depanneurs WHERE statut = 'LIBRE' AND gabarit = '%s'", strings.ReplaceAll(req.Gabarit, "'", "")))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	bestDepID := ""
	bestDist := 999999.0
	var startLat, startLng float64
	for rows.Next() {
		var id string
		var lat, lng float64
		if rows.Scan(&id, &lat, &lng) == nil {
			d := haversineKm(req.Lat, req.Lng, lat, lng)
			if d < bestDist {
				bestDist = d
				bestDepID = id
				startLat = lat
				startLng = lng
			}
		}
	}
	if bestDepID == "" {
		writeJSON(w, 409, map[string]string{"error": "Aucun dépanneur libre disponible pour le gabarit " + req.Gabarit})
		return
	}
	if req.RouteKm > 0 {
		bestDist = math.Round(req.RouteKm*100) / 100
	}

	bestPartID := ""
	var coutPiece int64
	pieceQ := strings.TrimSpace(req.Piece)
	if pieceQ != "" {
		rStk, err := a.db.QueryContext(ctx, `
SELECT s.id, s.partenaire_id, s.prix_da, p.lat, p.lng
FROM stock_pieces s
JOIN partenaires_auto p ON p.id = s.partenaire_id
WHERE s.quantite > 0 AND (LOWER(s.designation) LIKE LOWER($1) OR LOWER(s.reference) LIKE LOWER($1) OR LOWER(s.vehicule) LIKE LOWER($1))
`, "%"+pieceQ+"%")
		if err == nil {
			defer rStk.Close()
			bestPartDist := 999999.0
			bestStockID := ""
			for rStk.Next() {
				var stkID, pID string
				var prix int64
				var pLat, pLng float64
				if rStk.Scan(&stkID, &pID, &prix, &pLat, &pLng) == nil {
					d := haversineKm(req.Lat, req.Lng, pLat, pLng)
					if d < bestPartDist {
						bestPartDist = d
						bestPartID = pID
						bestStockID = stkID
						coutPiece = prix
					}
				}
			}
			if bestStockID != "" {
				_, _ = a.db.ExecContext(ctx, `UPDATE stock_pieces SET quantite = quantite - 1 WHERE id = $1 AND quantite > 0`, bestStockID)
			}
		}
	}
	if bestPartID == "" {
		rPart, err := a.db.QueryContext(ctx, `SELECT id, lat, lng FROM partenaires_auto`)
		if err == nil {
			defer rPart.Close()
			bestPDist := 999999.0
			for rPart.Next() {
				var pID string
				var pLat, pLng float64
				if rPart.Scan(&pID, &pLat, &pLng) == nil {
					d := haversineKm(req.Lat, req.Lng, pLat, pLng)
					if d < bestPDist {
						bestPDist = d
						bestPartID = pID
					}
				}
			}
		}
	}

	coutKm := int64(math.Round(bestDist * float64(tarifKm)))
	totalDA := forfaitBase + coutKm + coutPiece
	initTrace := fmt.Sprintf(`[[%.6f,%.6f]]`, startLng, startLat)

	missionID := fmt.Sprintf("INT-%d", time.Now().UnixMilli())
	codeMission := fmt.Sprintf("%s-%s", compCode, time.Now().Format("150405"))

	_, err = a.db.ExecContext(ctx, `
INSERT INTO interventions (id, code_mission, compagnie_id, agence_id, wilaya, assure_nom, assure_tel, matricule_vehicule, vehicule_modele, type_sinistre, gabarit_requis, piece_demandee, sinistre_lat, sinistre_lng, depanneur_id, partenaire_id, distance_km, forfait_base, cout_km, cout_piece, total_da, statut, trace_gps_json)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,'EN_COURS',$22)
`, missionID, codeMission, req.CompagnieID, req.AgenceID, req.Wilaya, req.AssureNom, req.AssureTel, req.Matricule, req.Modele, req.TypeSinistre, req.Gabarit, req.Piece, req.Lat, req.Lng, bestDepID, bestPartID, bestDist, forfaitBase, coutKm, coutPiece, totalDA, initTrace)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}

	_, _ = a.db.ExecContext(ctx, `UPDATE depanneurs SET statut = 'EN_MISSION', updated_at = NOW() WHERE id = $1`, bestDepID)

	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"id":            missionID,
		"code_mission":  codeMission,
		"depanneur_id":  bestDepID,
		"partenaire_id": bestPartID,
		"distance_km":   bestDist,
		"total_da":      totalDA,
	})
}

func (a *application) handleAssistanceAddAgence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		CompagnieID string  `json:"compagnie_id"`
		CodeAgence  string  `json:"code_agence"`
		NomAgence   string  `json:"nom_agence"`
		Adresse     string  `json:"adresse"`
		Secteur     string  `json:"secteur"`
		Wilaya      string  `json:"wilaya"`
		Commune     string  `json:"commune"`
		Lat         float64 `json:"lat"`
		Lng         float64 `json:"lng"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CodeAgence == "" {
		writeJSON(w, 400, map[string]string{"error": "Numéro d'agence requis"})
		return
	}
	var compCode string = "ASSUR"
	_ = a.db.QueryRowContext(r.Context(), `SELECT code FROM compagnies_assurance WHERE id = $1`, req.CompagnieID).Scan(&compCode)
	fullNom := fmt.Sprintf("Agence N° %s — %s %s", strings.TrimSpace(req.CodeAgence), compCode, strings.TrimSpace(req.NomAgence))
	id := fmt.Sprintf("AG-%s-%d", compCode, time.Now().UnixMilli()%100000)
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO agences_assurance (id, compagnie_id, compagnie, code_agence, nom_agence, adresse, secteur, wilaya, commune, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		id, req.CompagnieID, compCode, req.CodeAgence, fullNom, req.Adresse, req.Secteur, req.Wilaya, req.Commune, req.Lat, req.Lng)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *application) handleAssistanceAddDepanneur(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		Nom       string  `json:"nom"`
		Tel       string  `json:"tel"`
		Matricule string  `json:"matricule"`
		Wilaya    string  `json:"wilaya"`
		Gabarit   string  `json:"gabarit"`
		Lat       float64 `json:"lat"`
		Lng       float64 `json:"lng"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Nom == "" {
		writeJSON(w, 400, map[string]string{"error": "Données dépanneur invalides"})
		return
	}
	id := fmt.Sprintf("DEP-%d", time.Now().UnixMilli()%100000)
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO depanneurs (id, nom_chauffeur, telephone, matricule, wilaya, gabarit, statut, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,'LIBRE',$7,$8)`,
		id, req.Nom, req.Tel, req.Matricule, req.Wilaya, req.Gabarit, req.Lat, req.Lng)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *application) handleAssistanceAddPartenaire(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		Nom     string  `json:"nom"`
		Type    string  `json:"type"`
		Wilaya  string  `json:"wilaya"`
		Commune string  `json:"commune"`
		Tel     string  `json:"tel"`
		Lat     float64 `json:"lat"`
		Lng     float64 `json:"lng"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Nom == "" {
		writeJSON(w, 400, map[string]string{"error": "Données partenaire invalides"})
		return
	}
	id := fmt.Sprintf("PART-%d", time.Now().UnixMilli()%100000)
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO partenaires_auto (id, nom, type_partenaire, wilaya, commune, telephone, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, req.Nom, req.Type, req.Wilaya, req.Commune, req.Tel, req.Lat, req.Lng)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *application) handleAssistanceAddStock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		PartenaireID string `json:"partenaire_id"`
		Categorie    string `json:"categorie"`
		Ref          string `json:"ref"`
		Designation  string `json:"designation"`
		Vehicule     string `json:"vehicule"`
		PrixDA       int64  `json:"prix_da"`
		Quantite     int    `json:"quantite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Designation == "" {
		writeJSON(w, 400, map[string]string{"error": "Données pièce invalides"})
		return
	}
	id := fmt.Sprintf("STK-%d", time.Now().UnixMilli()%100000)
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO stock_pieces (id, partenaire_id, categorie, reference, designation, vehicule, prix_da, quantite) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, req.PartenaireID, req.Categorie, req.Ref, req.Designation, req.Vehicule, req.PrixDA, req.Quantite)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *application) handleAssistanceMajGPS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	ctx := r.Context()
	var req struct {
		DepanneurID string  `json:"depanneur_id"`
		Lat         float64 `json:"lat"`
		Lng         float64 `json:"lng"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DepanneurID == "" {
		writeJSON(w, 400, map[string]string{"error": "Paramètres GPS invalides"})
		return
	}
	safeDep := strings.ReplaceAll(req.DepanneurID, "'", "")
	_, err := a.db.ExecContext(ctx, fmt.Sprintf("UPDATE depanneurs SET lat = %.6f, lng = %.6f, updated_at = NOW() WHERE id = '%s'", req.Lat, req.Lng, safeDep))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}

	var intervID, traceStr string
	qSel := fmt.Sprintf("SELECT id, trace_gps_json FROM interventions WHERE depanneur_id = '%s' AND statut = 'EN_COURS' ORDER BY created_at DESC LIMIT 1", safeDep)
	if err := a.db.QueryRowContext(ctx, qSel).Scan(&intervID, &traceStr); err == nil && intervID != "" {
		var pts [][]float64
		_ = json.Unmarshal([]byte(traceStr), &pts)
		pts = append(pts, []float64{req.Lng, req.Lat})
		if b, err := json.Marshal(pts); err == nil {
			qUpd := fmt.Sprintf("UPDATE interventions SET trace_gps_json = '%s' WHERE id = '%s'", strings.ReplaceAll(string(b), "'", ""), strings.ReplaceAll(intervID, "'", ""))
			_, _ = a.db.ExecContext(ctx, qUpd)
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (a *application) handleAssistancePhotos(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		InterventionID string   `json:"intervention_id"`
		PhotosAvant    []string `json:"photos_avant"`
		PhotosApres    []string `json:"photos_apres"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.InterventionID == "" {
		writeJSON(w, 400, map[string]string{"error": "Payload photos invalide"})
		return
	}
	avB, _ := json.Marshal(req.PhotosAvant)
	apB, _ := json.Marshal(req.PhotosApres)
	_, err := a.db.ExecContext(r.Context(), `UPDATE interventions SET photos_avant_json = $1, photos_apres_json = $2 WHERE id = $3`, string(avB), string(apB), req.InterventionID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (a *application) handleAssistanceCloturer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	ctx := r.Context()
	var req struct {
		InterventionID string `json:"intervention_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.InterventionID == "" {
		writeJSON(w, 400, map[string]string{"error": "ID intervention requis"})
		return
	}

	var depID, compID, code, wilaya, assure, matricule, modele, typeSin string
	var totalDA int64
	err := a.db.QueryRowContext(ctx, `
SELECT depanneur_id, compagnie_id, code_mission, wilaya, assure_nom, matricule_vehicule, vehicule_modele, type_sinistre, total_da
FROM interventions WHERE id = $1
`, req.InterventionID).Scan(&depID, &compID, &code, &wilaya, &assure, &matricule, &modele, &typeSin, &totalDA)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "Intervention introuvable"})
		return
	}

	var compNom string = compID
	_ = a.db.QueryRowContext(ctx, `SELECT nom FROM compagnies_assurance WHERE id = $1`, compID).Scan(&compNom)

	_, _ = a.db.ExecContext(ctx, `UPDATE interventions SET statut = 'TERMINEE', expert_synced = TRUE WHERE id = $1`, req.InterventionID)
	if depID != "" {
		_, _ = a.db.ExecContext(ctx, `UPDATE depanneurs SET statut = 'LIBRE', updated_at = NOW() WHERE id = $1`, depID)
	}

	var accID string
	if err := a.db.QueryRowContext(ctx, `SELECT id FROM expert_auto_accounts ORDER BY CASE WHEN id='EA-SUPERADMIN' THEN 1 ELSE 0 END LIMIT 1`).Scan(&accID); err != nil || accID == "" { accID = "EA-SUPERADMIN" }; if accID != "" {
		payload := fmt.Sprintf(`{"fields":{"f_caseNo":"%s","f_status":"Nouveau","f_insured":"%s","f_plate":"%s","f_brand":"%s","f_place":"%s","f_insurer":"%s","f_obs":"Importé depuis Salem-Sys Assistance [%s - %s] (%s - %d DA)"}}`,
			code, assure, matricule, modele, wilaya, compNom, compNom, wilaya, typeSin, totalDA)
		_, _ = a.db.ExecContext(ctx, `
INSERT INTO expert_auto_dossiers (id, account_id, claim_no, insurer, plate, vehicle, total_brut, total_net, payload_json)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)
ON CONFLICT (id) DO NOTHING
`, "EA-"+req.InterventionID, accID, code, compNom, matricule, modele, totalDA, payload)
	}

	writeJSON(w, 200, map[string]any{"ok": true, "expert_synced": true})
}

func (a *application) handleAssistanceSOS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = a.ensureAssistanceTables(ctx)
	if r.Method == http.MethodGet {
		var id, agID, nom, tel, mat, mod, sin, gab string
		var lat, lng float64
		err := a.db.QueryRowContext(ctx, `SELECT id, COALESCE(agence_id,''), assure_nom, assure_tel, matricule, modele, type_sinistre, gabarit, lat, lng FROM sos_assures WHERE statut = 'EN_ATTENTE' ORDER BY created_at DESC LIMIT 1`).Scan(&id, &agID, &nom, &tel, &mat, &mod, &sin, &gab, &lat, &lng)
		if err != nil {
			writeJSON(w, 200, map[string]any{"pending": false})
			return
		}
		writeJSON(w, 200, map[string]any{"pending": true, "id": id, "agence_id": agID, "assure_nom": nom, "assure_tel": tel, "matricule": mat, "modele": mod, "type_sinistre": sin, "gabarit": gab, "lat": lat, "lng": lng})
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			AgenceID     string  `json:"agence_id"`
			Action       string  `json:"action"`
			ID           string  `json:"id"`
			AssureNom    string  `json:"assure_nom"`
			AssureTel    string  `json:"assure_tel"`
			Matricule    string  `json:"matricule"`
			Modele       string  `json:"modele"`
			TypeSinistre string  `json:"type_sinistre"`
			Gabarit      string  `json:"gabarit"`
			Lat          float64 `json:"lat"`
			Lng          float64 `json:"lng"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Action == "ack" && req.ID != "" {
			_, _ = a.db.ExecContext(ctx, `UPDATE sos_assures SET statut = 'TRAITE' WHERE id = $1`, req.ID)
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		id := fmt.Sprintf("SOS-%d", time.Now().UnixMilli())
		_, err := a.db.ExecContext(ctx, `INSERT INTO sos_assures (id, agence_id, assure_nom, assure_tel, matricule, modele, type_sinistre, gabarit, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, req.AgenceID, req.AssureNom, req.AssureTel, req.Matricule, req.Modele, req.TypeSinistre, req.Gabarit, req.Lat, req.Lng)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": id})
		return
	}
	methodNotAllowed(w, "GET, POST")
}
func (a *application) handleAssistanceImportAgences(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		Rows []struct {
			CompagnieID, Secteur, CodeAgence, NomAgence, Adresse, Wilaya, Commune string
			Lat, Lng                                                              float64
		} `json:"rows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Import invalide"})
		return
	}
	added := 0
	for i, row := range req.Rows {
		if strings.TrimSpace(row.CodeAgence) == "" {
			continue
		}
		c := strings.TrimPrefix(row.CompagnieID, "COMP-")
		nom := fmt.Sprintf("Agence N° %s — %s %s", strings.TrimSpace(row.CodeAgence), c, strings.TrimSpace(row.NomAgence))
		id := fmt.Sprintf("AG-%s-%s-%d", c, strings.TrimSpace(row.CodeAgence), i)
		if _, err := a.db.ExecContext(r.Context(), `INSERT INTO agences_assurance (id, compagnie_id, compagnie, code_agence, nom_agence, adresse, secteur, wilaya, commune, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (id) DO NOTHING`, id, row.CompagnieID, c, row.CodeAgence, nom, row.Adresse, row.Secteur, row.Wilaya, row.Commune, row.Lat, row.Lng); err == nil {
			added++
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "added": added})
}
func (a *application) getAssistanceSession(r *http.Request) (string, string, string, string) {
	c, err := r.Cookie("salemsys_assur_sess")
	if err != nil || c.Value == "" {
		return "", "", "", ""
	}
	p := strings.Split(c.Value, "|")
	if len(p) < 4 {
		return "", "", "", ""
	}
	return p[0], p[1], p[2], p[3]
}
func (a *application) handleAssistanceLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	_ = a.ensureAssistanceTables(r.Context())
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	em := strings.TrimSpace(req.Email)
	pw := req.Password

	var nom, role, compID, sec, agID string
	if a.adminEmail != "" && strings.EqualFold(em, strings.TrimSpace(a.adminEmail)) && pw == a.adminPassword {
		nom = "Administrateur Salem-Sys"
		role = "SUPER_ADMIN"
	} else {
		emSql := strings.ToLower(strings.ReplaceAll(em, "'", ""))
		pwSql := strings.ReplaceAll(strings.TrimSpace(pw), "'", "")
		var id string
		q := fmt.Sprintf("SELECT id, nom, role, compagnie_id, secteur, agence_id FROM assistance_users WHERE LOWER(email)='%s' AND password='%s' LIMIT 1", emSql, pwSql)
		if err := a.db.QueryRowContext(r.Context(), q).Scan(&id, &nom, &role, &compID, &sec, &agID); err != nil {
			writeJSON(w, 401, map[string]string{"error": "Identifiant ou mot de passe incorrect"})
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "salemsys_assur_sess", Value: fmt.Sprintf("%s|%s|%s|%s|%s", role, compID, sec, agID, nom), Path: "/", HttpOnly: true, MaxAge: 604800})
	writeJSON(w, 200, map[string]any{"ok": true, "nom": nom, "role": role, "compagnie_id": compID, "secteur": sec, "agence_id": agID})
}
func (a *application) handleAssistanceLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "salemsys_assur_sess", Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (a *application) handleAssistanceMe(w http.ResponseWriter, r *http.Request) {
	if cGlob, errG := r.Cookie("salemsys_admin"); errG == nil && cGlob.Value != "" {
		writeJSON(w, 200, map[string]any{"authenticated": true, "role": "SUPER_ADMIN", "compagnie_id": "", "secteur": "", "agence_id": "", "nom": "Administrateur Render"})
		return
	}
	c, err := r.Cookie("salemsys_assur_sess")
	if err != nil || c.Value == "" {
		writeJSON(w, 200, map[string]any{"authenticated": false})
		return
	}
	p := strings.Split(c.Value, "|")
	if len(p) < 5 {
		writeJSON(w, 200, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, 200, map[string]any{"authenticated": true, "role": p[0], "compagnie_id": p[1], "secteur": p[2], "agence_id": p[3], "nom": p[4]})
}

func (a *application) handleAssistanceUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = a.ensureAssistanceTables(ctx)
	if r.Method == http.MethodGet {
		type Usr struct{ ID, Email, Nom, Role, CompagnieID, Secteur, AgenceID string }
		var list []Usr
		rows, err := a.db.QueryContext(ctx, `SELECT id, email, nom, role, compagnie_id, secteur, agence_id FROM assistance_users ORDER BY role, nom`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var u Usr
				if rows.Scan(&u.ID, &u.Email, &u.Nom, &u.Role, &u.CompagnieID, &u.Secteur, &u.AgenceID) == nil {
					list = append(list, u)
				}
			}
		}
		writeJSON(w, 200, list)
		return
	}
	if r.Method == http.MethodPost {
		var req struct{ Action, ID, Email, Password, Nom, Role, CompagnieID, Secteur, AgenceID string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Action == "delete" && req.ID != "" {
			_, _ = a.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM assistance_users WHERE id='%s'", strings.ReplaceAll(req.ID, "'", "")))
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		id := fmt.Sprintf("USR-%d", time.Now().UnixMilli()%100000)
		q := fmt.Sprintf("INSERT INTO assistance_users (id, email, password, nom, role, compagnie_id, secteur, agence_id) VALUES ('%s','%s','%s','%s','%s','%s','%s','%s')",
			id, strings.ToLower(strings.ReplaceAll(req.Email, "'", "")), strings.ReplaceAll(req.Password, "'", ""), strings.ReplaceAll(req.Nom, "'", ""),
			strings.ReplaceAll(req.Role, "'", ""), strings.ReplaceAll(req.CompagnieID, "'", ""), strings.ReplaceAll(req.Secteur, "'", ""), strings.ReplaceAll(req.AgenceID, "'", ""))
		if _, err := a.db.ExecContext(ctx, q); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": id})
		return
	}
	methodNotAllowed(w, "GET, POST")
}
func (a *application) handleAssistanceCompanyOptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req struct {
		CompagnieID, OptionsJSON string
		Forfait, TarifKm         int64
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cid := strings.ReplaceAll(req.CompagnieID, "'", "")
	opt := strings.ReplaceAll(req.OptionsJSON, "'", "")
	q := fmt.Sprintf("UPDATE compagnies_assurance SET options_json='%s', forfait_urbain_da=%d, tarif_km_da=%d WHERE id='%s'", opt, req.Forfait, req.TarifKm, cid)
	if _, err := a.db.ExecContext(r.Context(), q); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
