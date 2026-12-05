package main

// extensionSlot presents one exclusive component slot of the shared
// executable-package lifecycle. The host defines these slots (extractionKinds)
// and the guarantees they carry, so it also describes them; the management
// screens render this description instead of branching on slot names.
// It is display data only: never sent back, never trusted as a permission.
type extensionSlot struct {
	Name          string   `json:"name"`
	Family        string   `json:"family"`
	Tag           string   `json:"tag"`
	Summary       string   `json:"summary"`
	Offer         string   `json:"offer"`
	Details       []string `json:"details"`
	Access        string   `json:"access"`
	SelectLabel   string   `json:"selectLabel"`
	SelectedLabel string   `json:"selectedLabel"`
	RemoveWarning string   `json:"removeWarning"`
	// Notices replace the generic message of an operation ("default": any).
	Notices map[string]string `json:"notices,omitempty"`
	// Refresh names the views to notify after a change: detail, catalogue or extensions.
	Refresh string `json:"refresh,omitempty"`
	// Consumer names the provider whose built-in adapter uses this slot. When
	// that provider is served otherwise (its package) or not loaded, Unused
	// says so: the slot's commands then act on no provider.
	Consumer string `json:"-"`
	Unused   string `json:"unused,omitempty"`
}

const (
	slotAnalysisStop   = "La désactivation arrête les analyses non enregistrées de ce type de média. Une sauvegarde déjà commencée se termine avant le changement d’état. Les médias, affiches et progressions déjà enregistrés restent disponibles."
	slotAnalysisScope  = "Il s’agit d’un composant d’analyse : les écrans, les lecteurs et les autres fonctions médias sont encore intégrés à Mosaune."
	slotDetailNotice   = "Présentation mise à jour. Les fichiers et métadonnées sont conservés."
	slotDetailFamily   = "Médias · fiches"
	slotDetailOffer    = "Présentation des fiches. Aucun accès aux fichiers ou au réseau."
	slotCatalogueOffer = "Organisation de votre collection. Aucun accès aux fichiers ou au réseau."
	slotRecognizeOffer = "Reconnaissance locale des noms et formats. Aucun accès au réseau."
)

func recognizerSlot(name, target string) extensionSlot {
	return extensionSlot{
		Name: name, Family: "Médias · reconnaissance", Tag: "Reconnaissance",
		Summary: "Identification locale des noms et formats pendant les scans.", Offer: slotRecognizeOffer,
		Details: []string{
			"Un seul reconnaisseur est choisi par type de média. En désactivant ou retirant le module choisi, les scans sont suspendus jusqu’à sa réactivation ou au choix d’un remplaçant.",
			"Reconnaît les formats, les titres et les numéros d’épisodes à partir des noms de fichiers. Ce module s’exécute uniquement pendant les analyses, sans accès au réseau.",
			slotAnalysisStop, slotAnalysisScope,
		},
		Access:      "Accès demandé : noms relatifs uniquement, aucun accès au contenu des fichiers, au réseau ou aux clés. Reconnaissance : " + target + ".",
		SelectLabel: "Utiliser pour les scans", SelectedLabel: "Utilisé pour les scans",
		RemoveWarning: "Choisissez un autre reconnaisseur pour poursuivre les scans si celui-ci était choisi.",
	}
}

func catalogueSlot(name string) extensionSlot {
	return extensionSlot{
		Name: name, Family: "Médias · catalogue", Tag: "Catalogue",
		Summary: "Regroupement et ordre des médias à partir des informations du catalogue.", Offer: slotCatalogueOffer,
		Details: []string{
			"Définit les groupes, leurs titres et l’ordre des fichiers à partir des métadonnées déjà visibles pour votre compte. Aucun accès aux fichiers, chemins, réseau ou clés.",
			"Un seul module est choisi par catalogue. S’il est désactivé ou retiré, les fichiers s’affichent individuellement. Les informations et progressions restent conservées. La réactivation reforme les groupes sans nouveau scan.",
		},
		Access:      "Organisation du catalogue · Métadonnées visibles uniquement, sans chemins, fichiers, réseau ou clés. Ce module choisit les regroupements et leur ordre d’affichage.",
		SelectLabel: "Utiliser pour le catalogue", SelectedLabel: "Utilisé pour le catalogue",
		RemoveWarning: "Les fichiers seront affichés individuellement si ce module était choisi.",
		Notices: map[string]string{
			"remove":  "Organisation désactivée. Les fichiers restent accessibles individuellement ; les données sont conservées.",
			"disable": "Organisation désactivée. Les fichiers restent accessibles individuellement ; les données sont conservées.",
			"default": "Module de catalogue mis à jour. Son choix est indiqué sur cette fiche.",
		},
		Refresh: "catalogue",
	}
}

func detailSlot(name, summary, access, warning string, details ...string) extensionSlot {
	return extensionSlot{
		Name: name, Family: slotDetailFamily, Tag: "Fiches médias", Summary: summary, Offer: slotDetailOffer,
		Details: details, Access: access,
		SelectLabel: "Utiliser pour les fiches", SelectedLabel: "Utilisé pour les fiches", RemoveWarning: warning,
		Notices: map[string]string{"default": slotDetailNotice}, Refresh: "detail",
	}
}

var extensionSlots = map[string]extensionSlot{
	"acquisition": {
		Name: "Demandes de téléchargement", Family: "Médias · demandes", Tag: "Demandes",
		Summary: "Préparation des ajouts et du suivi auprès des services de téléchargement.",
		Offer:   "Préparation des demandes et du suivi. Les clés restent dans Mosaune.",
		Details: []string{
			"Définit les opérations réseau, prépare les demandes et interprète leur suivi : progression, blocages et disponibilité des films et épisodes. Ce composant est commun à Films et Séries.",
			"Activez puis sélectionnez un remplaçant pour l’utiliser. Sa désactivation suspend les nouveaux échanges et le suivi dans Mosaune. Les services continuent de gérer les demandes déjà reçues.",
		},
		Access:      "Prépare les ajouts et recherches auprès des services de téléchargement, dans le périmètre de la demande confirmée. Mosaune contrôle les saisons et conserve les clés ainsi que les chemins existants.",
		SelectLabel: "Utiliser pour les demandes", SelectedLabel: "Utilisé pour les demandes",
		RemoveWarning: "Les nouveaux échanges de téléchargement de Mosaune sont suspendus.",
		Notices:       map[string]string{"default": "Composant de demandes mis à jour. Les demandes déjà envoyées sont conservées."},
		Refresh:       "extensions",
	},
	"music-results": {
		Name: "Albums et artistes MusicBrainz", Family: "Métadonnées · musique", Tag: "Métadonnées musicales",
		Summary: "Interprétation des résultats MusicBrainz en albums, artistes et pistes.",
		Offer:   "Interprétation des résultats musicaux. Les données enregistrées sont conservées.",
		Details: []string{
			"Interprète les résultats MusicBrainz pour proposer albums, artistes et pistes. Un seul module est choisi.",
			slotAnalysisStop, slotAnalysisScope,
		},
		Access:      "Interprétation des résultats MusicBrainz · albums, artistes et pistes, sans accès aux fichiers ni aux clés.",
		SelectLabel: "Utiliser pour les scans", SelectedLabel: "Utilisé pour les scans",
		RemoveWarning: "Choisissez un autre module pour poursuivre l’interprétation des résultats si celui-ci était choisi.",
		Notices:       map[string]string{"default": "Interprétation MusicBrainz mise à jour. Les albums et pistes déjà enregistrés sont conservés."},
		Refresh:       "extensions",
		Consumer:      "musicbrainz",
	},
	"films":  recognizerSlot("Reconnaissance des films", "Films"),
	"series": recognizerSlot("Reconnaissance des séries", "Séries"),
	"music":  recognizerSlot("Reconnaissance musicale", "Musique"),
	"audiotags": {
		Name: "Informations des fichiers musicaux", Family: "Métadonnées · fichiers locaux", Tag: "Informations musicales",
		Summary: "Titres, artistes, albums et pochettes intégrés aux fichiers.",
		Offer:   "Lecture limitée aux fichiers musicaux analysés. Aucun accès au réseau.",
		Details: []string{
			"Un seul lecteur est choisi pour les informations intégrées aux fichiers musicaux. Activer un autre lecteur ne le sélectionne pas automatiquement.",
			"Accès accordé à l’installation : blocs limités du fichier en cours, en lecture seule. Aucun choix de chemin, parcours des dossiers, accès au réseau ou aux clés.",
			"Si le lecteur choisi est désactivé ou retiré, les nouveaux fichiers utilisent leur nom. Aucun autre lecteur ne prend sa place automatiquement. Les fiches et pochettes enregistrées sont conservées ; les fichiers inchangés ne sont pas réanalysés.",
			slotAnalysisStop, slotAnalysisScope,
		},
		Access:      "Informations musicales · Accès demandé : lecture de blocs limités du seul fichier analysé. Aucun accès aux autres fichiers, au réseau ou aux clés.",
		SelectLabel: "Utiliser pour les scans", SelectedLabel: "Utilisé pour les scans",
		RemoveWarning: "Les nouvelles informations internes ne seront plus lues si ce lecteur était choisi.",
		Notices:       map[string]string{"remove": "Lecteur retiré. Les données enregistrées sont conservées ; aucun autre lecteur ne sera sélectionné automatiquement."},
	},
	"catalogue-films":  catalogueSlot("Catalogue des films"),
	"catalogue-series": catalogueSlot("Catalogue des séries"),
	"catalogue-music":  catalogueSlot("Catalogue musical"),
	"detail-series": detailSlot("Fiches des séries", "Saisons, libellés et ordre de la liste des épisodes.",
		"Présentation de fiche · Libellés et groupes à partir des informations autorisées uniquement, sans fichiers, chemins, réseau ni clés. Aucun code HTML ou JavaScript dans l’interface.",
		"Les épisodes restent accessibles dans une liste simple.",
		"Définit les saisons, leurs libellés, leur ordre et la liste des épisodes à partir des informations autorisées de la fiche. Aucun accès aux fichiers, chemins, réseau ou clés.",
		"Une seule présentation est choisie. La désactiver ou la retirer conserve tous les fichiers dans une liste simple, sans saisons. L’activation d’un remplaçant ne le sélectionne pas automatiquement."),
	"detail-information": detailSlot("Informations des fiches", "Résumé, informations, portraits et bandes-annonces des fiches.",
		"Rubriques de fiche · Textes, informations et références aux portraits/vidéos déjà connus. Aucun accès aux fichiers, chemins, réseau ou clés. Aucun code HTML ou JavaScript dans l’interface.",
		"Les rubriques seront masquées, les données restent conservées.",
		"Définit les rubriques, textes, informations, portraits et bandes-annonces des fiches à partir des métadonnées autorisées. Leur ordre et leurs libellés sont remplaçables ; le thème reste appliqué.",
		"La désactivation masque ces rubriques sans effacer les métadonnées. Le titre, les fichiers et les commandes restent disponibles. Activez puis sélectionnez explicitement un remplaçant."),
	"detail-header": detailSlot("En-têtes des fiches", "Titres et informations en haut des fiches films, séries et musique.",
		"En-têtes des fiches · Titres et informations à partir des métadonnées visibles. Aucun fichier, chemin, réseau ou clé. Textes échappés, composants du thème.",
		"Seul le titre simple reste affiché, sans informations enrichies.",
		"Compose le titre, le type, l’année, la durée, les genres, la note, l’accroche et la mention d’édition. Une autre extension peut choisir les textes et l’ordre des informations, avec les composants du thème.",
		"La désactivation conserve un titre simple et les commandes. Les métadonnées ne sont pas modifiées. Activez puis sélectionnez explicitement un remplaçant."),
	"detail-experience": detailSlot("Comportements des fiches", "Commandes, artistes, pistes, fichiers et présentation des suggestions.",
		"Comportements des fiches · Commandes déclaratives, artistes, listes et suggestions. Aucun script d’interface, chemin ou accès réseau. Les permissions restent contrôlées par Mosaune.",
		"Les commandes et listes spécialisées disparaissent ; les fichiers restent accessibles.",
		"Compose les commandes, les artistes, les listes de morceaux et fichiers, les rapprochements avec les pistes disponibles, le format de la pochette et la présentation des suggestions.",
		"Une seule extension est choisie. Sans elle, les commandes spécialisées et suggestions disparaissent ; une liste simple permet d’accéder aux fichiers conservés. Chaque action reste soumise aux permissions du compte."),
}

// slotPresentations is extensionSlots with the current use of each consumed
// slot: a slot whose provider no longer runs it is reported as unused. The
// slot, its module and the administrator's choices are kept unchanged.
func (c *catalog) slotPresentations() map[string]extensionSlot {
	out := make(map[string]extensionSlot, len(extensionSlots))
	for kind, s := range extensionSlots {
		if s.Consumer != "" {
			p := c.provider(s.Consumer)
			if bound, ok := p.(moduleBackedProvider); ok && bound.providerModule().slot == kind {
				out[kind] = s
				continue
			}
			if p == nil {
				s.Unused = "Ce composant n’est utilisé par aucun fournisseur chargé par ce serveur. Il reste installé avec vos choix."
			} else {
				s.Unused = p.Info().Name + " n’utilise plus ce composant : il est servi par son paquet installé, géré dans Fournisseurs. Ce module reste installé avec vos choix ; ses boutons n’agissent pas sur " + p.Info().Name + "."
			}
		}
		out[kind] = s
	}
	return out
}
