// 账本以八位小数结算，保留有效位，避免小额扣款显示成零。
export function formatBalanceChange(value: number) {
  const [units, fraction] = Math.abs(value).toFixed(8).split('.')
  return `${value < 0 ? '-' : '+'}$${units}.${fraction.replace(/0+$/, '').padEnd(2, '0')}`
}
