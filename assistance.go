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
`CREATE TABLE IF NOT EXISTS agences_assurance (
id TEXT PRIMARY KEY,
compagnie TEXT NOT NULL,
nom_agence TEXT NOT NULL,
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
agence_id TEXT NOT NULL DEFAULT 'AG-DZ-01',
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
photos_avant_json TEXT NOT NULL DEFAULT '[]',
photos_apres_json TEXT NOT NULL DEFAULT '[]',
expert_synced BOOLEAN NOT NULL DEFAULT FALSE,
created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
		"ALTER TABLE depanneurs ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE partenaires_auto ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
		"ALTER TABLE stock_pieces ADD COLUMN IF NOT EXISTS categorie TEXT NOT NULL DEFAULT 'Carrosserie'",
		"CREATE TABLE IF NOT EXISTS sos_assures (id TEXT PRIMARY KEY, assure_nom TEXT, assure_tel TEXT, matricule TEXT, modele TEXT, type_sinistre TEXT, gabarit TEXT, lat DOUBLE PRECISION, lng DOUBLE PRECISION, statut TEXT DEFAULT 'EN_ATTENTE', created_at TIMESTAMPTZ DEFAULT NOW())",
		"ALTER TABLE interventions ADD COLUMN IF NOT EXISTS wilaya TEXT NOT NULL DEFAULT '16 - Alger'",
}
for _, q := range queries {
if _, err := a.db.ExecContext(ctx, q); err != nil {
return err
}
}

var cnt int
if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM depanneurs`).Scan(&cnt); err == nil && cnt == 0 {
seeds := []string{
`INSERT INTO depanneurs (id, nom_chauffeur, telephone, matricule, wilaya, gabarit, statut, lat, lng) VALUES
('DEP-16-01', 'Karim Benali', '0550 12 34 56', '114829-116-16', '16 - Alger', 'Plateau', 'LIBRE', 36.7667, 3.0333),
('DEP-16-02', 'Sofiane Khelifi', '0770 88 22 11', '075320-115-16', '16 - Alger', 'Grue', 'LIBRE', 36.7485, 3.0415),
('DEP-31-01', 'Mourad Belkacem', '0661 33 44 55', '084210-118-31', '31 - Oran', 'Plateau', 'LIBRE', 35.6971, -0.6308),
('DEP-25-01', 'Hichem Boudiaf', '0554 77 88 99', '091120-117-25', '25 - Constantine', 'Plateau', 'LIBRE', 36.3650, 6.6147),
('DEP-19-01', 'Adel Zerrouki', '0772 19 28 37', '102345-120-19', '19 - Sétif', 'Grue', 'LIBRE', 36.1898, 5.4108),
('DEP-23-01', 'Nabil Hamdi', '0662 91 82 73', '065432-116-23', '23 - Annaba', 'Plateau', 'LIBRE', 36.9000, 7.7667)`,
`INSERT INTO partenaires_auto (id, nom, type_partenaire, wilaya, commune, telephone, lat, lng) VALUES
('PART-16-01', 'Centre Multi-Pièces & Vitrage El Biar', 'Garage & Pièces', '16 - Alger', 'El Biar', '023 45 12 10', 36.7640, 3.0365),
('PART-16-02', 'Carrosserie & Mécanique Hydra', 'Garage Agréé', '16 - Alger', 'Hydra', '023 60 88 44', 36.7460, 3.0390),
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
mux.HandleFunc("/assure", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "text/html; charset=utf-8"); _, _ = w.Write(assureAppHTML) })
	mux.HandleFunc("/api/assistance/sos-assure", a.handleAssistanceSOS)
	mux.HandleFunc("/chauffeur", func(w http.ResponseWriter, r *http.Request) {
w.Header().Set("Content-Type", "text/html; charset=utf-8")
_, _ = w.Write(chauffeurAppHTML)
})

mux.HandleFunc("/api/assistance/etat-flotte", a.handleAssistanceEtatFlotte)
mux.HandleFunc("/api/assistance/dispatch", a.handleAssistanceDispatch)
mux.HandleFunc("/api/assistance/maj-gps", a.handleAssistanceMajGPS)
mux.HandleFunc("/api/assistance/photos", a.handleAssistancePhotos)
mux.HandleFunc("/api/assistance/cloturer", a.handleAssistanceCloturer)
	mux.HandleFunc("/api/assistance/reset-flotte", func(w http.ResponseWriter, r *http.Request) { _, _ = a.db.ExecContext(r.Context(), `UPDATE depanneurs SET statut = 'LIBRE'`); writeJSON(w, 200, map[string]bool{"ok": true}) })
mux.HandleFunc("/api/assistance/depanneur", a.handleAssistanceAddDepanneur)
mux.HandleFunc("/api/assistance/partenaire", a.handleAssistanceAddPartenaire)
mux.HandleFunc("/api/assistance/stock", a.handleAssistanceAddStock)
}

func (a *application) handleAssistanceEtatFlotte(w http.ResponseWriter, r *http.Request) {
ctx := r.Context()
if err := a.ensureAssistanceTables(ctx); err != nil {
writeJSON(w, 500, map[string]string{"error": err.Error()})
return
}

type Dep struct {
ID, Nom, Tel, Matricule, Wilaya, Gabarit, Statut string
Lat, Lng                                         float64
}
var deps []Dep
rows, err := a.db.QueryContext(ctx, `SELECT id, nom_chauffeur, telephone, matricule, wilaya, gabarit, statut, lat, lng FROM depanneurs ORDER BY wilaya, id`)
if err == nil {
defer rows.Close()
for rows.Next() {
var d Dep
if rows.Scan(&d.ID, &d.Nom, &d.Tel, &d.Matricule, &d.Wilaya, &d.Gabarit, &d.Statut, &d.Lat, &d.Lng) == nil {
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
ID, Code, Wilaya, AssureNom, AssureTel, Matricule, Modele, TypeSinistre, Gabarit, Piece string
Lat, Lng, DistanceKm                                                                   float64
DepanneurID, PartenaireID, Statut                                                      string
ForfaitBase, CoutKm, CoutPiece, TotalDA                                                int64
PhotosAvant, PhotosApres                                                               string
ExpertSynced                                                                           bool
}
var intervs []Interv
r4, err := a.db.QueryContext(ctx, `SELECT id, code_mission, wilaya, assure_nom, assure_tel, matricule_vehicule, vehicule_modele, type_sinistre, gabarit_requis, piece_demandee, sinistre_lat, sinistre_lng, depanneur_id, partenaire_id, distance_km, forfait_base, cout_km, cout_piece, total_da, statut, photos_avant_json, photos_apres_json, expert_synced FROM interventions ORDER BY created_at DESC LIMIT 50`)
if err == nil {
defer r4.Close()
for r4.Next() {
var iv Interv
if r4.Scan(&iv.ID, &iv.Code, &iv.Wilaya, &iv.AssureNom, &iv.AssureTel, &iv.Matricule, &iv.Modele, &iv.TypeSinistre, &iv.Gabarit, &iv.Piece, &iv.Lat, &iv.Lng, &iv.DepanneurID, &iv.PartenaireID, &iv.DistanceKm, &iv.ForfaitBase, &iv.CoutKm, &iv.CoutPiece, &iv.TotalDA, &iv.Statut, &iv.PhotosAvant, &iv.PhotosApres, &iv.ExpertSynced) == nil {
intervs = append(intervs, iv)
}
}
}

writeJSON(w, 200, map[string]any{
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

// 1. Sélection automatique du dépanneur libre le plus proche (sur tout le territoire national)
rows, err := a.db.QueryContext(ctx, `SELECT id, lat, lng FROM depanneurs WHERE statut = 'LIBRE' AND gabarit = $1`, req.Gabarit)
if err != nil {
writeJSON(w, 500, map[string]string{"error": err.Error()})
return
}
defer rows.Close()

bestDepID := ""
bestDist := 999999.0
for rows.Next() {
var id string
var lat, lng float64
if rows.Scan(&id, &lat, &lng) == nil {
d := haversineKm(req.Lat, req.Lng, lat, lng)
if d < bestDist {
bestDist = d
bestDepID = id
}
}
}
if bestDepID == "" {
writeJSON(w, 409, map[string]string{"error": "Aucun dépanneur libre disponible pour le gabarit " + req.Gabarit})
return
}

// 2. Smart Routing vers le garage/magasin le plus proche ayant la pièce demandée (toutes catégories)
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

// Si aucune pièce spécifique ou pièce non trouvée, orienter vers le garage partenaire le plus proche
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

var forfaitBase int64 = 3500
coutKm := int64(math.Round(bestDist * 150))
totalDA := forfaitBase + coutKm + coutPiece

missionID := fmt.Sprintf("INT-%d", time.Now().UnixMilli())
codeMission := fmt.Sprintf("DZ-%s", time.Now().Format("150405"))

_, err = a.db.ExecContext(ctx, `
INSERT INTO interventions (id, code_mission, wilaya, assure_nom, assure_tel, matricule_vehicule, vehicule_modele, type_sinistre, gabarit_requis, piece_demandee, sinistre_lat, sinistre_lng, depanneur_id, partenaire_id, distance_km, forfait_base, cout_km, cout_piece, total_da, statut)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'EN_COURS')
`, missionID, codeMission, req.Wilaya, req.AssureNom, req.AssureTel, req.Matricule, req.Modele, req.TypeSinistre, req.Gabarit, req.Piece, req.Lat, req.Lng, bestDepID, bestPartID, bestDist, forfaitBase, coutKm, coutPiece, totalDA)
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
var req struct {
DepanneurID string  `json:"depanneur_id"`
Lat         float64 `json:"lat"`
Lng         float64 `json:"lng"`
}
if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DepanneurID == "" {
writeJSON(w, 400, map[string]string{"error": "Paramètres GPS invalides"})
return
}
_, err := a.db.ExecContext(r.Context(), `UPDATE depanneurs SET lat = $1, lng = $2, updated_at = NOW() WHERE id = $3`, req.Lat, req.Lng, req.DepanneurID)
if err != nil {
writeJSON(w, 500, map[string]string{"error": err.Error()})
return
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

var depID, code, wilaya, assure, matricule, modele, typeSin string
var totalDA int64
err := a.db.QueryRowContext(ctx, `
SELECT depanneur_id, code_mission, wilaya, assure_nom, matricule_vehicule, vehicule_modele, type_sinistre, total_da
FROM interventions WHERE id = $1
`, req.InterventionID).Scan(&depID, &code, &wilaya, &assure, &matricule, &modele, &typeSin, &totalDA)
if err != nil {
writeJSON(w, 404, map[string]string{"error": "Intervention introuvable"})
return
}

_, _ = a.db.ExecContext(ctx, `UPDATE interventions SET statut = 'TERMINEE', expert_synced = TRUE WHERE id = $1`, req.InterventionID)
if depID != "" {
_, _ = a.db.ExecContext(ctx, `UPDATE depanneurs SET statut = 'LIBRE', updated_at = NOW() WHERE id = $1`, depID)
}

var accID string
if err := a.db.QueryRowContext(ctx, `SELECT id FROM expert_auto_accounts LIMIT 1`).Scan(&accID); err == nil && accID != "" {
payload := fmt.Sprintf(`{"fields":{"f_caseNo":"%s","f_status":"Nouveau","f_insured":"%s","f_plate":"%s","f_brand":"%s","f_place":"%s","f_insurer":"Assurance Assistance DZ","f_obs":"Importé depuis Salem-Sys Assistance [%s] (%s - %d DA)"}}`,
code, assure, matricule, modele, wilaya, wilaya, typeSin, totalDA)
_, _ = a.db.ExecContext(ctx, `
INSERT INTO expert_auto_dossiers (id, account_id, claim_no, insurer, plate, vehicle, total_brut, total_net, payload_json)
VALUES ($1, $2, $3, 'Assurance Assistance DZ', $4, $5, $6, $6, $7)
ON CONFLICT (id) DO NOTHING
`, "EA-"+req.InterventionID, accID, code, matricule, modele, totalDA, payload)
}

writeJSON(w, 200, map[string]any{"ok": true, "expert_synced": true})
}
func (a *application) handleAssistanceSOS(w http.ResponseWriter, r *http.Request) {
ctx := r.Context()
_ = a.ensureAssistanceTables(ctx)
if r.Method == http.MethodGet {
var id, nom, tel, mat, mod, sin, gab string
var lat, lng float64
err := a.db.QueryRowContext(ctx, `SELECT id, assure_nom, assure_tel, matricule, modele, type_sinistre, gabarit, lat, lng FROM sos_assures WHERE statut = 'EN_ATTENTE' ORDER BY created_at DESC LIMIT 1`).Scan(&id, &nom, &tel, &mat, &mod, &sin, &gab, &lat, &lng)
if err != nil {
writeJSON(w, 200, map[string]any{"pending": false})
return
}
writeJSON(w, 200, map[string]any{"pending": true, "id": id, "assure_nom": nom, "assure_tel": tel, "matricule": mat, "modele": mod, "type_sinistre": sin, "gabarit": gab, "lat": lat, "lng": lng})
return
}
if r.Method == http.MethodPost {
var req struct {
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
_, err := a.db.ExecContext(ctx, `INSERT INTO sos_assures (id, assure_nom, assure_tel, matricule, modele, type_sinistre, gabarit, lat, lng) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
id, req.AssureNom, req.AssureTel, req.Matricule, req.Modele, req.TypeSinistre, req.Gabarit, req.Lat, req.Lng)
if err != nil {
writeJSON(w, 500, map[string]string{"error": err.Error()})
return
}
writeJSON(w, 200, map[string]any{"ok": true, "id": id})
return
}
methodNotAllowed(w, "GET, POST")
}
