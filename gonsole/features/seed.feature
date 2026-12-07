Feature: Rejecting seed while a mail relay is set
  A program can name the setting that holds its mail relay. While that
  setting holds a value, seed and its preview exit 1 before they apply
  any schema step or store any demo data, unless the command line passes
  -allow-mail-relay. A value of only spaces counts as unset. A program
  that names no mail relay setting seeds whatever its settings hold and
  offers no such flag. The program here is myapp, whose settings start
  with MYAPP_.

  Scenario: A seed with -yes rejects while the mail relay setting is set
    Given a program whose mail relay setting is "SMTP_HOST"
    And the environment holds "smtp.example.com" in "MYAPP_SMTP_HOST"
    When the operator runs "seed -yes"
    Then the command exits with code 1
    And the error output is "myapp: seed: MYAPP_SMTP_HOST is set, pass -allow-mail-relay to store the demo data anyway"
    And no schema step ran
    And the seed hook did not run

  Scenario: The seed preview rejects while the mail relay setting is set
    Given a program whose mail relay setting is "SMTP_HOST"
    And the environment holds "smtp.example.com" in "MYAPP_SMTP_HOST"
    When the operator runs "seed"
    Then the command exits with code 1
    And the output is empty
    And the error output is "myapp: seed: MYAPP_SMTP_HOST is set, pass -allow-mail-relay to store the demo data anyway"

  Scenario: A seed with -yes and -allow-mail-relay stores the demo data while the mail relay setting is set
    Given a program whose mail relay setting is "SMTP_HOST"
    And the environment holds "smtp.example.com" in "MYAPP_SMTP_HOST"
    When the operator runs "seed -yes -allow-mail-relay"
    Then the command exits with code 0
    And the schema step "accounts" ran
    And the seed hook ran
    And the error output holds the line "myapp: demo data is for development only, never seed a production database"

  Scenario: The seed preview with -allow-mail-relay previews while the mail relay setting is set
    Given a program whose mail relay setting is "SMTP_HOST"
    And the environment holds "smtp.example.com" in "MYAPP_SMTP_HOST"
    When the operator runs "seed -allow-mail-relay"
    Then the command exits with code 0
    And the output is "would store the demo data"
    And no schema step ran
    And the seed hook did not run

  Scenario: A mail relay setting of only spaces counts as unset
    Given a program whose mail relay setting is "SMTP_HOST"
    And the environment holds "   " in "MYAPP_SMTP_HOST"
    When the operator runs "seed -yes"
    Then the command exits with code 0
    And the seed hook ran

  Scenario: -allow-mail-relay changes nothing while the mail relay setting is unset
    Given a program whose mail relay setting is "SMTP_HOST"
    When the operator runs "seed -yes -allow-mail-relay"
    Then the command exits with code 0
    And the schema step "accounts" ran
    And the seed hook ran

  Scenario: The seed help page of a program with a mail relay setting lists -allow-mail-relay
    Given a program whose mail relay setting is "SMTP_HOST"
    When the operator runs "seed -h"
    Then the command exits with code 0
    And the output holds "-allow-mail-relay"
    And the output holds "store the demo data although a mail relay is set"

  Scenario: A program with no mail relay setting seeds while a mail relay is set
    Given a program with no mail relay setting
    And the environment holds "smtp.example.com" in "MYAPP_SMTP_HOST"
    When the operator runs "seed -yes"
    Then the command exits with code 0
    And the seed hook ran

  Scenario: A program with no mail relay setting answers -allow-mail-relay as an undefined flag
    Given a program with no mail relay setting
    When the operator runs "seed -yes -allow-mail-relay"
    Then the command exits with code 2
    And the error output holds the line "myapp: seed: flag provided but not defined: -allow-mail-relay"
    And the seed hook did not run
