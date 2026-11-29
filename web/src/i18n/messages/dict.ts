/** Dict is a translation of the English message table T: every key must be present. */
export type Dict<T> = { readonly [K in keyof T]: string }
