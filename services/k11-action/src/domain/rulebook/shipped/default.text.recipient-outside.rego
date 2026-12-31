package rule

deny if count(input.facts.recipients.external_domains) > 0
