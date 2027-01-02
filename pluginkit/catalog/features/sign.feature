Feature: Checking a list before it is signed
  A signed list reaches every site within hours, and a mistake in it
  cannot be called back. So the next list is compared with the last one
  before it is signed. No plugin can disappear, no build, no source and
  no decentralized identifier (DID) can change, and a plugin that was
  closed cannot open again by accident. A plugin that does harm can
  always be closed.

  Background:
    Given it is 2027-01-02, and a list can be valid for 90 days
    And the last list has the serial 20, the open plugin "events" and the closed plugin "gallery"

  Scenario: The next list is signed
    Given the next list adds the version 0.0.2 of "events"
    When the next list is signed
    Then a program that last read the list 20 finds the version 0.0.2 of "events"

  Scenario: A plugin is closed
    Given the next list closes "events" because "it sends mail to strangers"
    When the next list is signed
    Then a program that last read the list 20 is told that "events" was closed because "it sends mail to strangers"

  Scenario: A plugin that disappears stops the list
    Given the next list does not name "events"
    When the next list is signed
    Then it is not signed, because of "events" and "closed_reason"

  Scenario: A build that changes stops the list
    Given the next list has another checksum for the build of "events"
    When the next list is signed
    Then it is not signed, because of "events" and "0.0.1"

  Scenario: A build that gets another version stops the list
    Given the next list calls the version 0.0.1 of "events" 0.0.2
    When the next list is signed
    Then it is not signed, because of "events", "0.0.2" and "0.0.1"

  Scenario: A source that changes stops the list
    Given the next list has another checksum for the source of "events"
    When the next list is signed
    Then it is not signed, because of "events", "0.0.1" and "source"

  Scenario: A version with the source of another one stops the list
    Given the next list adds the version 0.0.2 of "events"
    And the next list gives the version 0.0.2 of "events" the source of the version 0.0.1
    When the next list is signed
    Then it is not signed, because of "events", "0.0.2", "source" and "0.0.1"

  Scenario: A plugin gets its DID
    Given the next list gives "events" the DID "did:example:events"
    When the next list is signed
    Then a program that last read the list 20 reads the DID "did:example:events" of "events"

  Scenario: A DID that changes stops the list
    Given the last list gives "events" the DID "did:example:events"
    And the next list gives "events" the DID "did:example:bookings"
    When the next list is signed
    Then it is not signed, because of "did:example:bookings" and "did:example:events"

  Scenario: A DID that two plugins share stops the list
    Given the next list gives "events" the DID "did:example:a1b2"
    And the next list gives "gallery" the DID "did:example:a1b2"
    When the next list is signed
    Then it is not signed, because of "gallery", "did:example:a1b2" and "events"

  Scenario: A store that gets another version stops the list
    Given the last list has the store of the version 0.22.0
    And the next list gives the same store the version 0.23.0
    When the next list is signed
    Then it is not signed, because of "0.23.0" and "0.22.0"

  Scenario: A closed plugin that opens again by accident stops the list
    Given the next list opens "gallery"
    When the next list is signed
    Then it is not signed, because of "gallery" and "it lets strangers read drafts"

  Scenario: A closed plugin opens again when the repository says so
    Given the next list opens "gallery"
    And the repository says that "gallery" opens again
    When the next list is signed
    Then a program that last read the list 20 finds the version 0.3.0 of "gallery"

  Scenario: A last list that did not arrive stops the next one
    Given the last list did not arrive
    When the next list is signed
    Then it is not signed, because of "no last list"

  Scenario: A last list that somebody else signed stops the next one
    Given somebody else signed the last list
    When the next list is signed
    Then it is not signed, because of "last list" and "signature"

  Scenario Outline: A list that no program could use for long is not signed
    Given the next list has the serial <serial> and is valid until <date>
    When the next list is signed
    Then it is not signed, because of "<text>"

    Examples:
      | serial        | date       | text          |
      | 20            | 2027-03-01 | 20            |
      | 1798848000000 | 2027-03-01 | 1798848000000 |
      | 30            | 2027-01-02 | 2027-01-02    |
      | 30            | 2117-01-02 | 2117-01-02    |

  Scenario: The key of the timestamp file cannot sign a list
    When the next list is signed with the timestamp key
    Then it is not signed, because of "signature"

  Scenario Outline: A list too large for the programs is found before it is signed too
    Given the programs read a list of at most 100 bytes
    When the next list is <step>
    Then it is not signed, because of "100 bytes"

    Examples:
      | step    |
      | checked |
      | signed  |
