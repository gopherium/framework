Feature: Searching the plugins of a list
  A person looks for a plugin by its name, its author or what it does.
  Each word of the search has to start a word of the plugin. The nearest
  plugin comes first. A plugin that was closed never shows.

  Background:
    Given a list with the plugins
      | id         | name            | author      | description                       |
      | bookings   | Events Calendar | Maria Perez | Shows a month of dates.           |
      | events     | Bookings        | Example Lab | Takes reservations.               |
      | shop       | WooCommerce     | Example Lab | Sells things on a site.           |
      | alarms     | Alarms          | Maria Perez | Sends a mail before events start. |
      | guest-list | Guest List      | Events Club | Counts who comes.                 |
      | old-events | Old Events      | Maria Perez | Shows dates.                      |
    And "old-events" was closed because "it lets strangers read drafts"

  Scenario: The nearest plugin comes first
    When a person searches for "events"
    Then they see "events", "bookings", "guest-list" and "alarms" in that order

  Scenario: Every word has to match, in any order
    When a person searches for "mail alarms"
    Then they see "alarms"

  Scenario: A word in the middle of a name is found by its capital
    When a person searches for "commerce"
    Then they see "shop"

  Scenario: Letters inside a word are not found
    When a person searches for "vents"
    Then they see no plugin

  Scenario: An empty search shows every open plugin by its name
    When a person searches for ""
    Then they see "alarms", "events", "bookings", "guest-list" and "shop" in that order

  Scenario: The plugins of one author are found
    When a person looks for the author "maria perez"
    Then they see "alarms" and "bookings" in that order

  Scenario: A search can ask for an author too
    When a person searches for "events" by the author "example"
    Then they see "events"
