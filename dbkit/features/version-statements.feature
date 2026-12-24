Feature: A statement in the transaction of each migration version
  An owner of migrations can hand Migrate one statement for each of its
  SQL migration versions. Migrate runs the statement of a version in the
  transaction that applies the version, right after goose writes the
  version's row. So the statement commits with its version or not at
  all. A run that stops after a version committed keeps the statement of
  that version, and a version whose statement fails rolls back whole.
  Migrate rejects a statement it cannot run in the transaction of a
  version before it runs anything. With no statements, Migrate runs as
  it did before. Each scenario runs on PostgreSQL and on SQLite, except
  the one tagged @postgres-only, since SQLite rejects every SQL migration
  marked NO TRANSACTION whether or not it has a statement. The
  statements here write their version to the table recorded_versions.

  @wip
  Scenario: Each version runs its statement as it commits
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    And a statement for each version that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns no error
    And the version table holds the versions 1 and 2
    And "recorded_versions" holds the numbers 1 and 2

  @wip
  Scenario: A run with no statements applies the migrations as it did before
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    When the owner runs Migrate
    Then Migrate returns no error
    And the version table holds the versions 1 and 2
    And "recorded_versions" holds no number

  @wip
  Scenario: A version with no statement runs as it did before
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    And a statement for version 2 alone that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns no error
    And the version table holds the versions 1 and 2
    And "recorded_versions" holds the number 2 alone

  @wip
  Scenario: A migration that fails leaves its statement unrun and keeps the statements of the versions before it
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    And the owner's SQL migration 3, which fails
    And a statement for each version that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns an error from the migration 3
    And the version table holds the versions 1 and 2
    And "recorded_versions" holds the numbers 1 and 2

  @wip
  Scenario: A statement that fails rolls back the migration and the row of its version
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    And a statement for version 1 that writes its number to "recorded_versions"
    And a statement for version 2 that fails
    When the owner runs Migrate
    Then Migrate returns an error holding "dbkit: run the statement of version 2"
    And the version table holds the version 1 alone
    And the database holds no table of the migration 2
    And "recorded_versions" holds the number 1 alone

  @wip
  Scenario: A run with nothing pending runs no statement
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migrations 1 and 2, which each create a table
    And a statement for each version that writes its number to "recorded_versions"
    And the owner ran Migrate once
    When the owner runs Migrate
    Then Migrate returns no error
    And "recorded_versions" holds the numbers 1 and 2, once each

  @wip
  Scenario: A new version runs its own statement alone
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migration 1, which creates a table
    And a statement for each version that writes its number to "recorded_versions"
    And the owner ran Migrate once
    And the owner adds the SQL migration 2, which creates a table
    And a statement for version 2 that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns no error
    And the version table holds the versions 1 and 2
    And "recorded_versions" holds the numbers 1 and 2, once each

  @wip
  Scenario: Migrate rejects a statement for a version no migration has before it runs anything
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migration 1, which creates a table
    And a statement for version 2 that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns the error "dbkit: the option StatementsByVersion holds version 2, which no migration has"
    And the database holds no version table
    And the database holds no table of the migration 1

  @wip
  Scenario: Migrate rejects a statement for a Go migration before it runs anything
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migration 1, which creates a table
    And the owner's Go migration 2, which creates a table
    And a statement for version 2 that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns the error "dbkit: the option StatementsByVersion holds version 2, a Go migration, but only a SQL migration runs a statement in its transaction"
    And the database holds no version table
    And the database holds no table of the migration 1

  @wip @postgres-only
  Scenario: Migrate rejects a statement for a SQL migration marked NO TRANSACTION before it runs anything
    Given a database that holds the table "recorded_versions"
    And the owner's SQL migration 1, which creates a table
    And the owner's SQL migration 2, which is marked NO TRANSACTION and creates a table
    And a statement for version 2 that writes its number to "recorded_versions"
    When the owner runs Migrate
    Then Migrate returns the error "dbkit: the option StatementsByVersion holds version 2, whose SQL migration 00002_migration.sql is marked NO TRANSACTION"
    And the database holds no version table
    And the database holds no table of the migration 1
