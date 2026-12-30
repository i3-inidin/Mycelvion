package rule

# A mail or an invitation leaves with a recipient outside. Nobody knows who will read a ticket.
deny if {
	input.facts.ibans.count > 0
	leaves
}

leaves if count(input.facts.recipients.external_domains) > 0

leaves if input.action == "ticket.create"
