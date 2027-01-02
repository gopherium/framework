Feature: Checking a plugin before a repository lists it
  Anyone can offer a plugin to a repository. The repository says what it
  asks of a plugin: which licenses it takes, which ids are not free and
  how long a text can be. The check names every broken rule at once, so
  an author corrects all of them in one go. What the list already has is
  not checked again, so a rule that gets stricter stops no update.
  A plugin can have a decentralized identifier, a DID. It belongs to one
  plugin and never changes, wherever its authors publish the plugin.

  Background:
    Given a repository that lists the plugin "events" called "Events"
    And it reserves the id "feed" and the name "Feed"
    And it takes the licenses "Apache-2.0" and "MIT"

  Scenario: A new plugin that follows the rules is accepted
    When an author offers the plugin "photo-gallery" called "Photo Gallery"
    Then it is accepted

  Scenario: Every broken rule is named at once
    Given an author's plugin has the license "BUSL-1.1" and the source address "http://example.com/gallery"
    When an author offers the plugin "Photo_Gallery" called "Photo  Gallery"
    Then it is not accepted, because of "id", "name", "license" and "source_url"

  Scenario Outline: An id or a name that reads like another one is not free
    When an author offers the plugin "<id>" called "<name>"
    Then it is not accepted, because of "<text>"

    Examples:
      | id        | name       | text   |
      | ev-ents   | Bookings   | events |
      | bookings  | EVENTS!    | Events |
      | feed      | Bookings   | feed   |
      | bookings  | F e e d    | Feed   |

  Scenario: A name with a letter of another alphabet is not accepted
    When an author offers the plugin "bookings" called "\u0415vents"
    Then it is not accepted, because of "\u0415vents"

  Scenario: A plugin can have several authors
    Given an author's plugin has the authors "Maria Perez" and "Ana Lopez"
    When an author offers the plugin "bookings" called "Bookings"
    Then it is accepted

  Scenario: A plugin without a page for security reports is not accepted
    Given an author's plugin has no security contact
    When an author offers the plugin "bookings" called "Bookings"
    Then it is not accepted, because of "security contact"

  Scenario: The DID of another plugin is not free
    Given "events" has the DID "did:example:a1b2"
    And an author's plugin has the DID "did:example:a1b2"
    When an author offers the plugin "bookings" called "Bookings"
    Then it is not accepted, because of "did:example:a1b2" and "events"

  Scenario: The DID of a listed plugin cannot change
    Given "events" has the DID "did:example:events"
    When the author of "events" changes its DID to "did:example:bookings"
    Then it is not accepted, because of "did:example:bookings" and "did:example:events"

  Scenario: The id of a closed plugin stays taken
    Given "events" was closed because "it lets strangers read drafts"
    When an author offers the plugin "events" called "Events"
    Then it is not accepted, because of "events" and "it lets strangers read drafts"

  Scenario: A new version of a listed plugin is accepted under stricter rules
    Given "events" has the license "MIT"
    And the repository now takes only the license "Apache-2.0" and names of 3 characters
    When the author of "events" offers the version 0.0.2
    Then it is accepted

  Scenario: An author changes only their address under stricter rules
    Given the repository now takes only the license "Apache-2.0" and names of 3 characters
    When the author of "events" changes their address to "https://example.com/maria"
    Then it is accepted

  Scenario: A fix for an older version is accepted
    When an author offers the plugin "gallery" with the versions "2.0.0, 1.4.3, 1.4.2"
    Then it is accepted

  Scenario Outline: Versions a program cannot put in order are not accepted
    When an author offers the plugin "gallery" with the versions "<versions>"
    Then it is not accepted, because of "<text>"

    Examples:
      | versions     | text       |
      | 1.4.2, 2.0.0 | 2.0.0      |
      | 2.0.0, 2.0.0 | 2.0.0      |
      | v2.0.0       | v2.0.0     |
      | 2.0.0-beta.1 | 2.0.0-beta |
