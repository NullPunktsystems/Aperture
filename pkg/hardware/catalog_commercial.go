//go:build !internal_research

package hardware

func filterCatalogForBuild(all []CatalogEntry) []CatalogEntry {
	return sanitizeCommercialCatalog(all)
}
