// The items of the installation guide.

package readiness

// ID is the number of an item in the installation guide, or the name of a check that has none.
type ID string

// The items (docs/operations/installation.md, sections 1 and 3).
const (
	Units          ID = "R-01"
	KeyStore       ID = "R-02"
	Storage        ID = "R-03"
	Edge           ID = "R-04"
	Egress         ID = "R-05"
	TimeStamps     ID = "R-06"
	Models         ID = "R-07"
	IDP            ID = "R-08"
	Groups         ID = "R-09"
	Applications   ID = "R-10"
	Mailboxes      ID = "R-11"
	Ceremony       ID = "R-12"
	Repository     ID = "R-13"
	Representation ID = "R-14"
	Features       ID = "R-15"
	Configurations ID = "R-16"
	Chain          ID = "chain"
	Events         ID = "events"
	QuestionPath   ID = "question-path"
)

const (
	notYet    = "This version of the program does not look at it."
	forPeople = "No program can see it, and nobody has confirmed it."
)

// guide lists every item in the order of the installation guide, with what a report says when nothing was found
// out about it.
var guide = []struct {
	id     ID
	title  string
	unseen string
}{
	{Units, "Every unit answers under its own name and is ready", "Nothing was found out about the units."},
	{KeyStore, "The key store signs, and K18 serves all purposes with it", notYet},
	{Storage, "The database lets nobody in without rights; the object storage can be written", notYet},
	{Edge, "The public address has a certificate for its name that is valid for 30 more days", notYet},
	{Egress, "The hosts outside that the installation needs can be reached", notYet},
	{TimeStamps, "Checkpoints of the evidence chain get qualified time stamps", notYet},
	{Models, "Every configured model answers through K10", notYet},
	{IDP, "The connection to the IdP works", notYet},
	{Groups, "The mapped groups exist at the IdP, and an administrator group has a member", notYet},
	{Applications, "The app registrations in Microsoft 365 have the consent they need and no more", notYet},
	{Mailboxes, "The management scope for mailboxes exists in Exchange Online", notYet},
	{Ceremony, "Two people have held the root ceremony on a machine without a network", forPeople},
	{Repository, "Configuration and policy sets are in a repository with a protected branch and review", forPeople},
	{Representation, "The employee representatives are informed, and the DPIA has begun", forPeople},
	{Features, "Every area has people for the feature switches, and they have seen the list", notYet},
	{Configurations, "No configuration of a unit contains a credential", notYet},
	{Chain, "The evidence chain takes entries, signs them and gets time stamps without a gap", notYet},
	{Events, "The event transport lets nobody in without rights, and every unit has its own", notYet},
	{QuestionPath, "A test person gets an answer with citations and evidence", notYet},
}

// Confirmable reports whether a person confirms an item, because no program can see it.
func Confirmable(id ID) bool {
	return id == Ceremony || id == Repository || id == Representation
}
