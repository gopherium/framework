Feature: Linking on a machine without Go
  The machine that links a program needs no Go installation. The store
  brings the compiler and the linker, and nothing the machine sets for a
  Go of its own changes the program.

  Background:
    Given the store of the program "greeter" 1.4.0
    And the plugin "hello" compiled against the store

  Scenario: A machine with no go command links the program
    Given the machine finds no go command
    When the program is linked with "hello"
    Then the program greets with "hello"

  Scenario: The settings of the machine change nothing
    Given the machine sets GOROOT, GOFLAGS and GOEXPERIMENT
    When the program is linked with "hello"
    Then it holds the same bytes as on a machine that sets none of them
