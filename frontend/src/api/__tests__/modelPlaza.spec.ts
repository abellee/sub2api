import { describe, expect, it } from 'vitest'
import { parseModelPlazaPriceResponse } from '../modelPlaza'

describe('parseModelPlazaPriceResponse', () => {
  it('preserves decimal price digits before JSON number parsing can round them', () => {
    const parsed = parseModelPlazaPriceResponse('{"groups":[{"models":[{"pricing":{"input_price":0.00000123456789,"per_request_price":1.234567890123456789e-7}}]}]}') as {
      groups: Array<{ models: Array<{ pricing: { input_price: string; per_request_price: string } }> }>
    }
    expect(parsed.groups[0].models[0].pricing).toEqual({
      input_price: '0.00000123456789',
      per_request_price: '1.234567890123456789e-7',
    })
  })

  it('清除缓存报价中的浮点尾数，并保留精确字符串和有效小数位', () => {
    const parsed = parseModelPlazaPriceResponse(
      '{"cache_write_12h_price":0.000019999999999999998,"input_price":"0.000019999999999999998","output_price":0.00000123456789123456,"cache_read_price":0.00001999999999999999801}'
    )
    expect(parsed).toEqual({
      cache_write_12h_price: '0.00002',
      input_price: '0.000019999999999999998',
      output_price: '0.00000123456789123456',
      cache_read_price: '0.00001999999999999999801',
    })
  })

  it('does not rewrite unrelated numbers or numbers inside strings', () => {
    const parsed = parseModelPlazaPriceResponse('{"id":1,"name":"input_price: 0.000001","pricing":{"input_price":null}}') as {
      id: number
      name: string
      pricing: { input_price: null }
    }
    expect(parsed).toEqual({ id: 1, name: 'input_price: 0.000001', pricing: { input_price: null } })
  })
})
