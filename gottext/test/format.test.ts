// SPDX-License-Identifier: Apache-2.0

import { afterEach, expect, test, vi } from 'vitest'

import {
	formatBytes,
	formatDate,
	formatList,
	formatMoney,
	formatNumber,
	formatTime,
	formatWeekday,
	rememberFormatLocale,
	rememberLocale,
} from '../src/index.js'

/** unitSymbols are the symbols of the units a number of bytes is written in, from the smallest up. */
const unitSymbols = ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB', 'ZB', 'YB'] as const

afterEach(() => {
	vi.unstubAllEnvs()
	rememberFormatLocale(undefined)
	rememberLocale('en-US')
})

test('writes a date day first with a two digit month and a four digit year', () => {
	rememberFormatLocale('es-ES')

	expect(formatDate(new Date(2026, 8, 30, 23, 30))).toBe('30/09/2026')
	expect(formatDate(new Date(2026, 6, 6))).toBe('06/07/2026')
})

test('writes a moment a server stored on the local day it fell', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'Pacific/Honolulu')

	expect(formatDate('2026-09-30T09:05:00Z')).toBe('29/09/2026')
})

test('writes a bare calendar day on the day it names in every time zone', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'America/New_York')

	expect(formatDate('2026-09-30')).toBe('30/09/2026')
})

test('writes a bare calendar day in the digits and calendar of the format locale whatever the interface locale', () => {
	rememberLocale('ar-EG')
	rememberFormatLocale('es-ES')

	expect(formatDate('2026-09-30')).toBe('30/09/2026')
})

test('writes a date with the options it is handed in the format locale', () => {
	rememberLocale('en-US')
	rememberFormatLocale('es-ES')

	expect(formatDate(new Date(2026, 6, 30), { month: 'long' })).toBe('julio')
})

test('writes a bare calendar day with only the parts it is handed in the format locale', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'UTC')

	expect(formatDate('2026-09-30', { month: 'long', year: 'numeric' })).toBe('septiembre de 2026')
	expect(formatDate('2026-09-30', { month: 'short', year: 'numeric' })).toBe(
		formatDate('2026-09-30T12:00:00Z', { month: 'short', year: 'numeric' }),
	)
})

test('keeps the year of a bare calendar day in a calendar of its own', () => {
	rememberFormatLocale('es-ES-u-ca-chinese')
	vi.stubEnv('TZ', 'UTC')

	expect(formatDate('2026-08-20')).toContain('2026')
	expect(formatDate('2026-08-20')).toBe(formatDate('2026-08-20T12:00:00Z'))
})

test.each<Intl.DateTimeFormatOptions>([
	{ calendar: 'chinese' },
	{ numberingSystem: 'arab' },
	{ era: 'long', year: 'numeric' },
	{ weekday: 'long', day: 'numeric' },
	{ day: 'numeric', hour: 'numeric' },
	{ day: 'numeric', hour: 'numeric', minute: '2-digit' },
	{ day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' },
	{ day: 'numeric', second: '2-digit', fractionalSecondDigits: 3 },
	{ day: 'numeric', hour: 'numeric', dayPeriod: 'long' },
	{ day: 'numeric', hour: 'numeric', hour12: false },
	{ day: 'numeric', hour: 'numeric', hourCycle: 'h23' },
	{ day: 'numeric', timeZoneName: 'short' },
])('writes a bare calendar day handed %o as midnight UTC on that day', (options) => {
	rememberFormatLocale('en-US')
	vi.stubEnv('TZ', 'UTC')

	expect(formatDate('2026-09-01', options)).toBe(formatDate('2026-09-01T00:00:00Z', options))
})

test('refuses a time style on a bare calendar day as on a timestamp', () => {
	rememberFormatLocale('en-US')

	expect(() => formatDate('2026-09-01', { timeStyle: 'short' })).toThrow(TypeError)
	expect(() => formatDate('2026-09-01T00:00:00Z', { timeStyle: 'short' })).toThrow(TypeError)
})

test('writes a time as two digit hours and minutes on the es-ES clock', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'UTC')

	expect(formatTime(new Date(2026, 8, 30, 21, 5))).toBe('21:05')
	expect(formatTime('2026-09-30T09:05:00Z')).toBe('09:05')
})

test('writes a bare wall clock time as the time it names in every time zone', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'America/Los_Angeles')

	expect(formatTime('09:30')).toBe('09:30')
	expect(formatTime('21:05')).toBe('21:05')
	expect(formatTime('00:00')).toBe('00:00')
	expect(formatTime('23:59')).toBe('23:59')
})

test('writes a bare wall clock time on the en-US clock as the time it names', () => {
	rememberFormatLocale('en-US')
	vi.stubEnv('TZ', 'Asia/Tokyo')

	expect(formatTime('09:30')).toBe('09:30 AM')
	expect(formatTime('21:05')).toBe('09:05 PM')
	expect(formatTime('00:00')).toBe('12:00 AM')
})

test('writes a timestamp a server stored on the reader clock, with or without a zone', () => {
	rememberFormatLocale('es-ES')
	vi.stubEnv('TZ', 'America/Los_Angeles')

	expect(formatTime('2026-09-30T09:05:00Z')).toBe('02:05')
	expect(formatTime('2026-09-30T09:05')).toBe('09:05')
})

test('writes nothing for an absent moment', () => {
	rememberFormatLocale('es-ES')

	expect(formatDate('')).toBe('')
	expect(formatTime('')).toBe('')
	expect(formatWeekday('')).toBe('')
})

test('groups the thousands of every number with a dot and writes decimals after a comma', () => {
	rememberFormatLocale('es-ES')

	expect(formatNumber(1234)).toBe('1.234')
	expect(formatNumber(1234.56)).toBe('1.234,56')
	expect(formatNumber(1234567)).toBe('1.234.567')
	expect(formatNumber(999)).toBe('999')
})

test('writes a number to the precision a screen asks for', () => {
	rememberFormatLocale('es-ES')

	expect(formatNumber(1.55, { maximumFractionDigits: 1 })).toBe('1,6')
})

test('groups the thousands even when the options a screen hands say otherwise', () => {
	rememberFormatLocale('es-ES')

	expect(formatNumber(1234, { useGrouping: false })).toBe('1.234')
})

test('writes an amount of euros after its number', () => {
	rememberFormatLocale('es-ES')

	expect(formatMoney(1234.56, 'EUR')).toBe('1.234,56 €')
})

test('writes a number of bytes in the largest unit that leaves it at one or more', () => {
	rememberFormatLocale('es-ES')

	expect(formatBytes(1, unitSymbols)).toBe('1 B')
	expect(formatBytes(694, unitSymbols)).toBe('694 B')
	expect(formatBytes(1023, unitSymbols)).toBe('1.023 B')
	expect(unitSymbols.map((_, step) => formatBytes(1024 ** step, unitSymbols))).toEqual([
		'1 B',
		'1 KB',
		'1 MB',
		'1 GB',
		'1 TB',
		'1 PB',
		'1 EB',
		'1 ZB',
		'1 YB',
	])
})

test('writes zero bytes in the smallest unit', () => {
	expect(formatBytes(0, unitSymbols)).toBe('0 B')
})

test('writes the unit symbols exactly as a screen hands them', () => {
	expect(formatBytes(694, ['bytes', 'KiB'])).toBe('694 bytes')
	expect(formatBytes(1024, ['bytes', 'KiB'])).toBe('1 KiB')
})

test('writes a number of bytes without decimals, or with the ones a screen asks for', () => {
	rememberFormatLocale('es-ES')

	expect(formatBytes(4.2 * 1024 ** 3, unitSymbols)).toBe('4 GB')
	expect(formatBytes(4.2 * 1024 ** 3, unitSymbols, { maximumFractionDigits: 1 })).toBe('4,2 GB')
	expect(formatBytes(5 * 1024 ** 3, unitSymbols, { maximumFractionDigits: 1 })).toBe('5 GB')
	expect(formatBytes(5 * 1024 ** 3, unitSymbols, { minimumFractionDigits: 1 })).toBe('5,0 GB')
	expect(formatBytes(4.26 * 1024 ** 3, unitSymbols, { minimumFractionDigits: 1 })).toBe('4,3 GB')
	expect(formatBytes(4.26 * 1024, unitSymbols, { minimumFractionDigits: 1, maximumFractionDigits: 2 })).toBe('4,26 KB')
	expect(formatBytes(4.26 * 1024 ** 3, unitSymbols, { maximumSignificantDigits: 2 })).toBe('4,3 GB')
})

test('writes a number of bytes without decimals when the options a screen hands name none', () => {
	rememberFormatLocale('es-ES')

	expect(formatBytes(4.26 * 1024 ** 3, unitSymbols, {})).toBe('4 GB')
	expect(formatBytes(4.26 * 1024 ** 3, unitSymbols, { maximumFractionDigits: undefined })).toBe('4 GB')
	expect(formatBytes(4.26 * 1024 ** 3, unitSymbols, { signDisplay: 'always' })).toBe('+4 GB')
})

test('keeps a number of bytes in its unit when the amount rounds up to the next one', () => {
	rememberFormatLocale('es-ES')

	expect(formatBytes(1024 ** 2 - 1, unitSymbols)).toBe('1.024 KB')
})

test('writes a number of bytes past the largest unit it is handed in that unit', () => {
	rememberFormatLocale('es-ES')

	expect(formatBytes(5 * 1024 ** 2, ['B', 'KB'])).toBe('5.120 KB')
	expect(formatBytes(5 * 1024, ['B'])).toBe('5.120 B')
})

test('keeps the format locale whatever language the interface stands in', () => {
	rememberLocale('en-US')
	rememberFormatLocale('es-ES')

	expect(formatDate(new Date(2026, 8, 30))).toBe('30/09/2026')
	expect(formatNumber(1234.56)).toBe('1.234,56')
})

test('writes the conventions of the format locale it is handed', () => {
	rememberFormatLocale('de-DE')

	expect(formatDate(new Date(2026, 8, 30))).toBe('30.09.2026')

	rememberFormatLocale('en-GB')

	expect(formatNumber(1234.5)).toBe('1,234.5')
})

test('writes in the interface locale until a format locale is remembered', () => {
	rememberLocale('en-US')

	expect(formatDate(new Date(2026, 8, 30))).toBe('09/30/2026')
	expect(formatNumber(1234.5)).toBe('1,234.5')
})

test('writes in the interface locale again once the format locale is forgotten', () => {
	rememberLocale('en-US')
	rememberFormatLocale('es-ES')

	rememberFormatLocale(undefined)

	expect(formatDate(new Date(2026, 8, 30))).toBe('09/30/2026')
})

test('names a weekday in the interface language whatever the format locale', () => {
	rememberFormatLocale('en-GB')
	rememberLocale('es-ES')

	expect(formatWeekday('2026-09-30')).toBe('miércoles')

	rememberLocale('en-US')

	expect(formatWeekday(new Date(2026, 8, 30))).toBe('Wednesday')
})

test('names the weekday a bare calendar day falls on in every time zone', () => {
	rememberLocale('en-US')
	vi.stubEnv('TZ', 'America/New_York')

	expect(formatWeekday('2026-09-30')).toBe('Wednesday')
})

test('joins a list the way the interface language writes one', () => {
	rememberFormatLocale('de-DE')
	rememberLocale('es-ES')

	expect(formatList(['Fecha de nacimiento', 'Talla de calzado'])).toBe('Fecha de nacimiento y Talla de calzado')

	rememberLocale('en-US')

	expect(formatList(['Birth date', 'Shoe size', 'Height'])).toBe('Birth date, Shoe size, Height')
})
