package wide

// 9.3 Notes, decisions and ideas: the analyses, registered in this order
// because later ones read the steps of earlier ones (a93_work with
// follow-through, the stalled items, the notes followed by work).
func init() {
	for _, a := range []*Analysis{
		a93FollowThrough(),
		a93StalledWork(),
		a93OnePieceAway(),
		a93IdeaToTask(),
		a93DecisionScorecard(),
		a93TopicsAnalysis(),
		a93ReadingToWorkAnalysis(),
		a93WorkFlow(),
		a93AutomationCandidates(),
	} {
		if a.Apps == nil {
			a.Apps = []string{}
		}
		if a.Charts == nil {
			a.Charts = []Chart{}
		}
		Register(a)
	}
}
