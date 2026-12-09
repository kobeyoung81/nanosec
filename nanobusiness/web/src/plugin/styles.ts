// The module's stylesheet, imported by both federation entries.
//
// The CSS was written from the start but nothing imported it, so the remote
// shipped JavaScript only: every class this module owns (the three-column grid,
// the editor height, the drawer width) was missing on the page and the console
// fell back to a single stacked column. Importing it here — once, from both
// entries — is what puts the utilities in the build. `styles.css` declares the
// plugin layer order and `vite-plugins/splitUtilityLayers.ts` keeps variants in
// the utilities layer, so the shell's own classes still win where they overlap.
import '../styles.css'
