# PROJECT_CONTEXT — Écosystème SalemSys — Version Gelée v1.0-stable (2026-12-30 01:15)

## 1. Dépôts, Commits & Tag Gelé (GitHub + Render + OneDrive + D:\)
- **salem-sys** ($ss) : fcab66b Fix scope w dans handleAssistanceMe
- **flexy-core** ($fc) : 21bab53 guichet multiservices uniquement sur page client revendeur | Tag gelé : 1.0-stable
- **Z-Scanner** ($zs) : a87e35d Z-Scanner v17 : camera arriere mobile, eclairage PC et OCR Idoom
- **Expert-Auto** : Intégré dans salem-sys (/expert-auto, /demo-expert-auto, APIs Neon)

## 2. État Validé & Gelé (1.0-stable)
- **Guichet Multiservices + Scanner (lexy-core)** : Affiché uniquement sur la page Client / Revendeur (_u.role === "reseller"), masqué chez l'Administrateur.
- **Agent GSM Windows (lexy-core/cmd/gsm-agent)** : Installateur Windows corrigé, mode simulation + port COM clé USB GSM, raccourci Bureau Configurer Agent GSM FlexyCore.
- **Coffre E-Voucher (lexy-core)** : Import multi-lots, contrôle des doublons et stock temps réel.
- **Z-Scanner (39)** : Lecture cartes Idoom 14 et 16 chiffres, export TPE/Ticket/TXT et retour rapide ← Salem-Sys.