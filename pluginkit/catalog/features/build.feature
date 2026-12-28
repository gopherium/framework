Feature: Finding the build of a plugin that fits a program
  A compiled plugin fits only the store it was compiled for. The list
  names the store of each version of the program and platform, and for
  each version of a plugin one build for every store it fits. A version
  that needs a newer program has no build for the store of an older one.
  A plugin that was closed stays on the list with the reason, and nobody
  can install it.

  Background:
    Given a list with the stores
      | program | platform    |
      | 0.21.0  | linux/amd64 |
      | 0.22.0  | linux/amd64 |
      | 0.22.0  | linux/arm64 |
    And the plugin "events" with the builds
      | version | program | platform    |
      | 0.0.2   | 0.22.0  | linux/amd64 |
      | 0.0.2   | 0.22.0  | linux/arm64 |
      | 0.0.1   | 0.22.0  | linux/amd64 |
      | 0.0.1   | 0.21.0  | linux/amd64 |

  Scenario: The newest version is found
    When a program 0.22.0 on linux/amd64 looks for "events"
    Then it finds the version 0.0.2 compiled for 0.22.0 on linux/amd64

  Scenario: Each platform has its own build
    When a program 0.22.0 on linux/arm64 looks for "events"
    Then it finds the version 0.0.2 compiled for 0.22.0 on linux/arm64

  Scenario: An older program gets the newest version that fits it
    When a program 0.21.0 on linux/amd64 looks for "events"
    Then it finds the version 0.0.1 compiled for 0.21.0 on linux/amd64

  Scenario: No version fits the program
    Given the plugin "gallery" with the builds
      | version | program | platform    |
      | 0.0.1   | 0.22.0  | linux/amd64 |
    When a program 0.21.0 on linux/amd64 looks for "gallery"
    Then it finds nothing, because no version of "gallery" fits it

  Scenario: The plugin is not on the list
    When a program 0.22.0 on linux/amd64 looks for "gallery"
    Then it finds nothing, because "gallery" is not on the list

  Scenario: The plugin was closed
    Given "events" was closed because "it lets strangers read drafts"
    When a program 0.22.0 on linux/amd64 looks for "events"
    Then it finds nothing, because "events" was closed: "it lets strangers read drafts"

  Scenario: The program has no store on the list
    When a program 0.20.0 on linux/amd64 looks for "events"
    Then it finds nothing, because the list has no store for 0.20.0 on linux/amd64
