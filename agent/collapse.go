package main

import "strings"

/*
 * CollapseTree — réduit l'arbre de profil en fusionnant les chaînes
 * de nœuds "pass-through" (un seul enfant, self_ns négligeable).
 *
 * Pourquoi côté agent et non côté UI :
 *   - Toutes les vues (/profile, flamegraph, call tree) bénéficient
 *     du même arbre simplifié.
 *   - L'UI reste simple — pas de logique de collapse en JS.
 *   - Les métriques (wall, cpu, mem) sont correctement agrégées.
 *
 * Algorithme :
 *   Un nœud est "collapsable" si :
 *     1. Il n'a qu'un seul enfant
 *     2. Son self_ns < seuil (< 1% du total ou < 1ms absolu)
 *        → il ne fait que déléguer, pas de travail propre
 *
 *   On fusionne la chaîne en un nœud synthétique dont :
 *     - name  = "A → B → C" (les 2 extrêmes + "…" si > 3)
 *     - value_ns = valeur du premier nœud de la chaîne
 *     - les enfants = enfants du dernier nœud de la chaîne
 *
 * Le paramètre minSelfNs définit le seuil de self_ns en dessous
 * duquel un nœud est considéré comme pass-through.
 * Valeur recommandée : 1% du total, minimum 500µs.
 */

const (
	collapseMinChain = 2 // fusionner seulement si ≥ 2 nœuds
	collapseMaxLabel = 3 // max de noms dans le label fusionné
)

// CollapseTree simplifie l'arbre en fusionnant les chaînes pass-through.
// totalNs sert à calculer le seuil relatif.
func CollapseTree(node *ProfileNode, totalNs uint64) *ProfileNode {
	if node == nil {
		return nil
	}
	// Seuil : 1% du total ou 500µs, le plus grand des deux
	thresh := totalNs / 100
	if thresh < 500_000 {
		thresh = 500_000
	}
	return collapseNode(node, thresh)
}

func collapseNode(node *ProfileNode, thresh uint64) *ProfileNode {
	if node == nil {
		return nil
	}

	// Collecter la chaîne depuis ce nœud
	chain := collectChain(node, thresh)

	// Nœud de sortie : le dernier de la chaîne
	last := chain[len(chain)-1]

	// Construire le nœud résultat
	out := &ProfileNode{
		ValueNs: node.ValueNs, // wall du premier (inclusif)
		CpuNs:   node.CpuNs,
		SelfNs:  last.SelfNs, // self du dernier (seul à en avoir)
		SelfCpu: last.SelfCpu,
		MemPeak: node.MemPeak,
	}

	if len(chain) == 1 {
		// Pas de fusion
		out.Name = node.Name
	} else {
		// Fusionner les noms
		out.Name = chainLabel(chain)
		// SelfNs = somme des self de tous les nœuds de la chaîne
		var selfSum, selfCpuSum uint64
		for _, n := range chain {
			selfSum += n.SelfNs
			selfCpuSum += n.SelfCpu
		}
		out.SelfNs = selfSum
		out.SelfCpu = selfCpuSum
	}

	// Récursion sur les enfants du dernier nœud de la chaîne
	for _, child := range last.Children {
		collapsed := collapseNode(child, thresh)
		if collapsed != nil {
			out.Children = append(out.Children, collapsed)
		}
	}

	return out
}

// collectChain descend la chaîne pass-through depuis node.
// S'arrête dès qu'un nœud a ≠1 enfant ou self_ns > thresh.
func collectChain(node *ProfileNode, thresh uint64) []*ProfileNode {
	chain := []*ProfileNode{node}
	cur := node
	for {
		if len(cur.Children) != 1 {
			break
		}
		next := cur.Children[0]
		// Si le nœud courant a du self significatif, il n'est pas
		// pass-through — on arrête la chaîne APRÈS lui (il est
		// déjà inclus), et on ne descend pas davantage.
		if cur.SelfNs > thresh {
			break
		}
		chain = append(chain, next)
		cur = next
	}
	return chain
}

// chainLabel construit le label d'une chaîne fusionnée.
// Format :
//
//	2 nœuds  : "A → B"
//	3 nœuds  : "A → B → C"
//	4+ nœuds : "A → … → C  (+N)"
func chainLabel(chain []*ProfileNode) string {
	n := len(chain)
	if n == 0 {
		return ""
	}

	// Extraire juste le nom de fonction (sans :lineno)
	fname := func(node *ProfileNode) string {
		name := node.Name
		if idx := strings.LastIndex(name, ":"); idx > 0 {
			// Vérifier que ce qui suit le : est numérique
			suffix := name[idx+1:]
			allDigits := len(suffix) > 0
			for _, c := range suffix {
				if c < '0' || c > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return name[:idx]
			}
		}
		return name
	}

	first := fname(chain[0])
	last := fname(chain[n-1])

	switch {
	case n <= collapseMaxLabel:
		parts := make([]string, n)
		for i, node := range chain {
			parts[i] = fname(node)
		}
		return strings.Join(parts, " → ")
	default:
		// Afficher premier, dernier et le compte intermédiaire
		middle := n - 2
		return first + " → … → " + last + " (+" + itoa(middle) + ")"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
