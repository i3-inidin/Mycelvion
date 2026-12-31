package rule

# Without an invoice that the target system itself has shown, nothing is paid.
deny if not owed

owed if {
	input.record.state == "open"
	input.record.creditor == input.parameters.creditor
	input.record.currency == input.parameters.currency
	is_number(input.record.amount_cents) # every number is smaller than a text
	input.parameters.amount_cents <= input.record.amount_cents
}
