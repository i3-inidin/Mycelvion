// What could not be checked, and what no package like this one shows. Without it a reader could take the
// result for more than it is.

package verification

// sum says it about an epoch.
func (c *check) sum(at *epoch) {
	report, stamps := c.report, at.Stamps
	if at.withheld > 0 {
		report.Unchecked.add("epoch %d: whether %d entries are unchanged. Their personal parts are left out, and "+
			"their leaves cover them too", at.Number, at.withheld)
	}
	if at.unknown > 0 {
		report.Unchecked.add("epoch %d: whether %d entries have only the fields they may have. This program does not "+
			"know their types, such as %s", at.Number, at.unknown, at.example)
	}
	switch {
	case stamps.Count == 0:
		report.Limits.add("epoch %d: no checkpoint has a time stamp. When the entries were written is only what the "+
			"installation says", at.Number)
	case c.trust.Authorities == nil:
		report.Unchecked.add("epoch %d: %d time stamps. No certificate was named that counts for them", at.Number,
			stamps.Count)
	case stamps.Size < at.next:
		report.Limits.add("epoch %d: the entries from number %d on have no time stamp in this package", at.Number,
			stamps.Size)
	}
}

// conclude says it about the package as a whole.
func (c *check) conclude() {
	report, selection := c.report, c.report.Package.Selection
	if c.trust.Keys == nil {
		report.Unchecked.add("who has signed. The keys come from the package itself, and no other ones were named")
	}
	if c.counted.Entries == 0 {
		report.Unchecked.add("anything about entries. There is none in the package")
	}
	if len(c.trust.Checkpoints) == 0 {
		report.Limits.add("whether the installation shows others another history. A checkpoint from an earlier " +
			"package or from a witness would show it")
	}
	if !selection.Gapless() {
		report.Limits.add("whether there are more entries of this run or area")
	} else if !selection.Everything() {
		report.Limits.add("whether the entries before the first one and after the last one belong to this time too")
	}
	if len(report.Epochs) > 0 && report.Epochs[0].Number > 1 {
		report.Limits.add("what stands in the epochs before epoch %d", report.Epochs[0].Number)
	}
}
