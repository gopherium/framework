Feature: A share's transaction that SQLite rolled back by itself
  SQLite can roll a whole transaction back when one of its statements
  fails, such as a write that is interrupted, a write to a full database
  or a conflict of INSERT OR ROLLBACK. A plugin that goes on after such
  a failure would write outside any transaction. So the share rejects
  every later statement of that transaction, and the plugin has to begin
  a new one. A failure that leaves the transaction open changes nothing.
  Each scenario runs on SQLite, since PostgreSQL itself rejects every
  statement after a failed one.

  Background:
    Given a SQLite database whose table "notes" holds no note
    And a plugin that began a transaction on its share and wrote the note "first"

  Scenario Outline: The share rejects the writes after a failure that rolled the transaction back
    When <failure>
    Then the failed statement returns the rolled back error and <reason>
    And writing the note "second" in the transaction returns the rolled back error
    And Rollback returns no error
    And the table "notes" holds no note

    Examples:
      | failure                                                        | reason                    |
      | a write of the transaction runs past its deadline              | the deadline error        |
      | a write that returns rows runs past its deadline               | the deadline error        |
      | a write of the transaction finds the database full             | SQLite's full error       |
      | an INSERT OR ROLLBACK of the transaction repeats a note's id   | SQLite's constraint error |

  Scenario: Commit says that nothing was stored
    When a write of the transaction runs past its deadline
    Then Commit returns the rolled back error
    And the table "notes" holds no note

  Scenario: A write that fails while the plugin still reads rows ends the transaction too
    Given the plugin reads the notes of the transaction and has not closed the rows
    When a write of the transaction runs past its deadline
    And the plugin closes the rows
    Then writing the note "second" in the transaction returns the rolled back error
    And Rollback returns no error
    And the table "notes" holds no note

  Scenario: Commit says that nothing was stored while the plugin still reads rows
    Given the plugin reads the notes of the transaction and has not closed the rows
    When a write of the transaction runs past its deadline
    Then Commit returns the rolled back error
    And the table "notes" holds no note

  Scenario: Rollback returns no error while the plugin still reads rows
    Given the plugin reads the notes of the transaction and has not closed the rows
    When a write of the transaction runs past its deadline
    Then Rollback returns no error
    And the table "notes" holds no note

  Scenario: The rows the plugin still reads end with the transaction
    Given the plugin reads the notes of the transaction and has not closed the rows
    When an INSERT OR ROLLBACK of the transaction repeats a note's id
    And the plugin reads the next row
    Then the read returns the rolled back error
    And writing the note "second" in the transaction returns the rolled back error
    And Rollback returns no error
    And the table "notes" holds no note

  Scenario Outline: The transaction goes on after a failure that left it open
    When <failure>
    Then the failed statement returns <reason> without the rolled back error
    And writing the note "second" in the transaction returns no error
    And Commit returns no error
    And the table "notes" holds the notes "first" and "second"

    Examples:
      | failure                                              | reason                    |
      | a read of the transaction runs past its deadline     | the deadline error        |
      | an INSERT of the transaction repeats a note's id     | SQLite's constraint error |

  Scenario: A read that fails while the plugin still reads rows leaves the transaction open
    Given the plugin reads the notes of the transaction and has not closed the rows
    When a read of the transaction runs past its deadline
    And the plugin closes the rows
    Then writing the note "second" in the transaction returns no error
    And Commit returns no error
    And the table "notes" holds the notes "first" and "second"

  Scenario: A read that fails while the plugin still reads the rows of a write leaves the transaction open
    Given the plugin reads the rows of a write that returns them and has not closed them
    When a read of the transaction runs past its deadline
    And the plugin reads the next row
    Then the read returns SQLite's interrupted error without the rolled back error
    And writing the note "second" in the transaction returns no error
    And Commit returns no error
    And the table "notes" holds 4 notes

  Scenario: The next transaction of the share works
    When a write of the transaction runs past its deadline
    And the plugin rolls the transaction back
    And the plugin writes the note "third" in a new transaction and commits it
    Then the table "notes" holds the note "third" alone
