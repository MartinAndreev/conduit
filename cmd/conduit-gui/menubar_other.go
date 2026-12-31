//go:build desktop && !darwin

package main

const hasMenuBar = false

func showMenuBar([][]menuItem, func(menuAction)) {}
