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
	Package        ID = "R-17"
	Machines       ID = "R-18"
	Chain          ID = "chain"
	Events         ID = "events"
	QuestionPath   ID = "question-path"
)

const (
	notYet    = "This version of the program does not look at it."
	forPeople = "No program can see it, and nobody has confirmed it."
)

// entry is an item as the guide describes it.
type entry struct {
	id ID
	// steps are those of the guide that belong to the item; a prerequisite has none.
	steps []int
	title string
	// toDo is what somebody has to do as long as the item has not passed.
	toDo string
	// unseen is what a report says when nothing was found out about the item.
	unseen string
}

// guide lists every item in the order of the installation guide. tools/check_contracts.py compares the
// numbers and the steps with it.
var guide = []entry{
	{Units, []int{6, 7}, "Every unit answers under its own name and is ready",
		"Start every unit that does not answer; each instance needs a credential of its own for its first " +
			"certificate. When many units wait for the same one, look at that one first. At the first start, " +
			"K14 waits for its permission: FORM=first-start and the same FORM_UNTIL on all of its instances.",
		"Nothing was found out about the units."},
	{KeyStore, []int{2}, "The key store signs, and K18 serves all purposes with it",
		"Set up the key store with one partition for K18 and another one for K22, each with its own login, " +
			"switch its audit log on, and unseal it after every restart.", notYet},
	{Storage, []int{4, 7}, "The database lets nobody in without rights; the object storage can be written",
		"Set up the database server and the object storage. Then let mycelvion-installer prepare make a database " +
			"and a login for each unit that has one.", notYet},
	{Edge, []int{5}, "The public address has a certificate for its name that is valid for 30 more days",
		"Enter the name in DNS and give K01 its certificate; K01 and K02 have the address as ISSUER.", notYet},
	{Egress, nil, "The hosts outside that the installation needs can be reached",
		"Open the ways to the IdP, the model providers, the sources and the time-stamping service, and to " +
			"nobody else.", notYet},
	{TimeStamps, []int{5}, "Checkpoints of the evidence chain get qualified time stamps",
		"Sign a contract with a qualified time-stamping service and enter it in the document of K13.", notYet},
	{Models, []int{11}, "Every configured model answers through K10",
		"Members of secret-admins store the credentials of the providers, members of model-admins enter the " +
			"models and the routing rules, and members of registry-admins admit the models.", notYet},
	{IDP, []int{9, 10}, "The connection to the IdP works",
		"Register Mycelvion at the IdP, enter the connection with its trust anchor in the document of K02, " +
			"start K02 again, and let somebody sign in.", notYet},
	{Groups, []int{9}, "The mapped groups exist at the IdP, and an administrator group has a member",
		"Enter the groups for roles and areas in the document of K02 by their identifiers at the IdP, and " +
			"give every role that is needed its members.", notYet},
	{Applications, []int{11}, "The app registrations in Microsoft 365 have the consent they need and no more",
		"Register the applications of K09 and K11, and give them the consent that the guide names.", notYet},
	{Mailboxes, []int{11}, "The management scope for mailboxes exists in Exchange Online",
		"Make the management scope from the group of the people who have switched standing orders on.", notYet},
	{Ceremony, []int{3}, "Two people have held the root ceremony on a machine without a network",
		"Hold the ceremony, let both people sign the record, and confirm it with the place of the record.",
		forPeople},
	{Repository, []int{5}, "Configuration and policy sets are in a repository with a protected branch and review",
		"Protect the main branch, let every change have a review, and confirm it with its name.",
		forPeople},
	{Representation, nil, "The employee representatives are informed, and the DPIA has begun",
		"Inform the representatives, begin the DPIA, and confirm it with the place of the record.", forPeople},
	{Features, []int{11}, "Every area has people for the feature switches, and they have seen the list",
		"Give the group feature-admins its members, and let one of them read the list of each area.", notYet},
	{Configurations, []int{5}, "No configuration of a unit contains a credential",
		"Take every credential out of the settings and documents, replace it by a new one, and store that in K18.",
		notYet},
	{Package, []int{1}, "The signatures of the package were checked before anything of it ran",
		"Check the signatures, keep the output, and confirm it with the place of the output.", forPeople},
	{Machines, nil, "Every machine has a time server, and the volumes of the data are encrypted",
		"Name a time server on every machine, encrypt the volumes of K13, K14 and the data stores, and " +
			"confirm it with the place of the record.", forPeople},
	{Chain, []int{7, 10}, "The evidence chain takes entries, signs them and gets time stamps without a gap",
		"Look at the health of the units of K13 and at the notices there.", notYet},
	{Events, []int{4, 5, 7}, "The event transport lets nobody in without rights, and every unit has its own",
		"Set up the event transport with the configuration that mycelvion-installer transport writes. Then let " +
			"mycelvion-installer prepare make the streams.",
		notYet},
	{QuestionPath, []int{12}, "A test person gets an answer with citations and evidence",
		"Connect a source, let a test person sign in and ask a question about it.", notYet},
}

// ByPeople returns the items that a person confirms, because no program can see them.
func ByPeople() []ID {
	var items []ID
	for _, each := range guide {
		if each.unseen == forPeople {
			items = append(items, each.id)
		}
	}
	return items
}
