package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// safeHandler protège n'importe quelle route HTTP contre les arrêts brutaux (panic)
func safeHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("[ALERTE STABILITE] Erreur critique recuperee sur %s : %v", r.URL.Path, err)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"success": false,
					"message": "Une erreur interne est survenue mais le serveur reste actif.",
				})
			}
		}()
		next(w, r)
	}
}

// configurerPoolDB stabilise les connexions PostgreSQL (évite les blocages sur Render ou PC)
func configurerPoolDB(db *sql.DB) {
	if db == nil {
		return
	}
	db.SetMaxOpenConns(25)                 // Limite à 25 connexions simultanées max
	db.SetMaxIdleConns(5)                  // Garde 5 connexions chaudes prêtes
	db.SetConnMaxLifetime(5 * time.Minute) // Recycle les connexions toutes les 5 minutes
	db.SetConnMaxIdleTime(2 * time.Minute) // Ferme les connexions inactives après 2 minutes
}

// reserverStockAtomique garantit qu'aucun e-voucher ou pare-brise ne soit vendu en double
func reserverStockAtomique(db *sql.DB, table string, stockID int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var qte int
	querySelect := fmt.Sprintf("SELECT quantite FROM %s WHERE id = $1 FOR UPDATE", table)
	if err := tx.QueryRow(querySelect, stockID).Scan(&qte); err != nil {
		return fmt.Errorf("article introuvable : %w", err)
	}
	if qte <= 0 {
		return fmt.Errorf("stock epuise")
	}

	queryUpdate := fmt.Sprintf("UPDATE %s SET quantite = quantite - 1 WHERE id = $1", table)
	if _, err := tx.Exec(queryUpdate, stockID); err != nil {
		return err
	}

	return tx.Commit()
}
