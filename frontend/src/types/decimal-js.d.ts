declare module 'decimal.js' {
  class Decimal {
    constructor(value: Decimal.Value)
    cmp(value: Decimal.Value): number
    isFinite(): boolean
    isZero(): boolean
    mul(value: Decimal.Value): Decimal
    toFixed(decimalPlaces?: number): string
    decimalPlaces(): number
    toNumber(): number
  }

  namespace Decimal {
    type Value = string | number | Decimal
  }

  export default Decimal
}
