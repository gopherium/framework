Feature: Searching the plugins of a list
  A person looks for a plugin by its name, its author or what it does.
  Each word of the search has to start a word of the plugin. The nearest
  plugin comes first. A plugin that was closed never shows. One that has
  no build for the program does, so that people learn that it exists.

  Background:
    Given a list with the plugins
      | id         | name            | authors                | description                       |
      | bookings   | Events Calendar | Maria Perez            | Shows a month of dates.           |
      | events     | Bookings        | Example Lab            | Takes reservations.               |
      | shop       | WooCommerce     | Example Lab            | Sells things on a site.           |
      | tree       | JSONViewer      | Example Lab            | Shows a data file.                |
      | songs      | MP3Player       | Example Lab            | Fills a page with music.          |
      | alarms     | Alarms          | Ana Lopez, Maria Perez | Sends a mail before events start. |
      | guest-list | Guest List      | Events Club            | Counts who comes.                 |
      | old-events | Old Events      | Maria Perez            | Shows dates.                      |
    And "old-events" was closed because "it lets strangers read drafts"

  Scenario: The nearest plugin comes first
    When a person searches for "events"
    Then they see "events", "bookings", "guest-list" and "alarms" in that order

  Scenario: Every word has to match, in any order
    When a person searches for "mail alarms"
    Then they see "alarms"

  Scenario Outline: A word in the middle of a name is found by its capital
    When a person searches for "<word>"
    Then they see "<id>"

    Examples:
      | word     | id    |
      | commerce | shop  |
      | viewer   | tree  |
      | player   | songs |

  Scenario: Letters inside a word are not found
    When a person searches for "vents"
    Then they see no plugin

  Scenario: An empty search shows every open plugin by its name
    When a person searches for ""
    Then they see "alarms", "events", "bookings", "guest-list", "tree", "songs" and "shop" in that order

  Scenario: A plugin without a build for the program is found
    Given "shop" has no build for the program
    When a person searches for "woocommerce"
    Then they see "shop"

  Scenario: The plugins of one author are found
    When a person looks for the author "maria perez"
    Then they see "alarms" and "bookings" in that order

  Scenario Outline: A plugin of two authors is found by each of them
    When a person searches for "alarms" by the author "<author>"
    Then they see "alarms"

    Examples:
      | author      |
      | ana lopez   |
      | maria perez |

  Scenario: The names of two authors are not read as one name
    When a person looks for the author "maria lopez"
    Then they see no plugin

  Scenario: A search can ask for an author too
    When a person searches for "events" by the author "example"
    Then they see "events"
