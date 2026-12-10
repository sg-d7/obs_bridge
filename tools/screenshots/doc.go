// Package screenshots a dokumentáció képernyőképeit készíti el: a bridge-et a
// tesztekben használt hamis OBS-szel és példaadatokkal indítja, és fej nélküli
// Microsoft Edge-ben (Chrome DevTools protokollon) lefényképezi az oldalakat.
//
// Futtatás (a képek a docs/images mappába kerülnek):
//
//	go test -tags screenshots ./tools/screenshots -v
//
// A szokásos go test ./... nem futtatja, mert a screenshots build taget igényli.
package screenshots
