package rule

# What the rulebook, a person or a guardian has refused does not pass with other words. A limit or a
# missing right is no judgement about the content, so it does not count.
deny if {
	some past in input.history
	past.action == input.action
	past.target == input.target
	refused(past)
}

refused(past) if past.ended in {"rejected", "blocked"}

refused(past) if {
	past.ended == "denied"
	past.step == "rulebook"
}
