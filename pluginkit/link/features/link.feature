Feature: Linking plugins into a program
  A program's packages are compiled once and kept in a store, together with
  Go's compiler and linker. Each plugin is compiled once against that store.
  A machine with no Go installation then links the plugins it wants into a
  program of its own, and a record says what that program was made from.

  Background:
    Given the store of the program "greeter" 1.4.0

  Scenario: A linked plugin runs in the program
    Given the plugin "hello" compiled against the store
    When the program is linked with "hello"
    Then the program greets with "hello"

  Scenario: The linked program is the one the go command builds
    Given the plugins "hello" and "poems" compiled against the store
    When the program is linked with "hello" and "poems"
    Then it holds the same bytes as the program the go command builds with both

  Scenario: A store linked with no plugin gives back its own program
    When the program is linked with no plugin
    Then it holds the same bytes as the program the store was made from

  Scenario: The order of the plugins changes nothing
    Given the plugins "hello" and "poems" compiled against the store
    When the program is linked with "hello" then "poems", and again with "poems" then "hello"
    Then both programs hold the same bytes
    And both have the same checksum of their inputs

  Scenario: The checksum of the inputs is known without the files
    Given the plugins "hello" and "poems" compiled against the store
    When the program is linked with "hello" and "poems"
    Then the checksums of the store and of both plugins alone give the checksum of its inputs

  Scenario: The record names what the program was linked from
    Given the plugin "hello" compiled against the store
    When the program is linked with "hello"
    Then the record names the store, "hello" with its version and the checksum of the program

  Scenario: The program names the modules of its plugins
    Given the plugin "hello" compiled against the store
    When the program is linked with "hello"
    Then the module list inside the program names the module of "hello"

  Scenario: The caller gives the program its build name
    When the program is linked with its build name set to "1.4.0-plugins-3fa9c1d2e4b7"
    Then the program says it is the build "1.4.0-plugins-3fa9c1d2e4b7"

  Scenario: A link that gives a variable of the program no value is rejected
    When the program is linked with no value for its variable "main.commit"
    Then it is rejected, and the error names "main.commit"

  Scenario: A damaged file of the store is rejected by name
    Given one byte of "packages/fmt.a" in the store changed
    When the store is read
    Then it is rejected as damaged, and the error names "packages/fmt.a"

  Scenario: A missing file of the store is rejected by name
    Given "tools/link" is gone from the store
    When the store is read
    Then it is rejected as damaged, and the error names "tools/link"

  Scenario: A changed manifest of a plugin is rejected
    Given the plugin "hello" compiled against the store
    And its "plugin.json" was edited afterwards
    When the plugin is read
    Then it is rejected as damaged, and the error names "plugin.json"

  Scenario: A plugin compiled for another version is rejected before the link
    Given the plugin "hello" compiled against the store of "greeter" 1.3.0
    When the program is linked with "hello"
    Then it is rejected, and the error names "hello", 1.3.0 and 1.4.0

  Scenario: Two plugins that share one library are linked with one copy of it
    Given the plugins "poems" and "songs", which both use version 0.2.0 of the library "verses"
    When the program is linked with "poems" and "songs"
    Then the program greets with "poems" and "songs"

  Scenario: Two plugins with two versions of one library are rejected
    Given the plugin "poems", which uses version 0.2.0 of the library "verses"
    And the plugin "songs", which uses version 0.3.0 of the library "verses"
    When the program is linked with "poems" and "songs"
    Then it is rejected, and the error names "poems", "songs", the library and both versions

  Scenario: A stopped link leaves nothing behind
    Given the plugin "hello" compiled against the store
    When the link with "hello" is stopped before it ends
    Then there is no program and no record
