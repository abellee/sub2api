import { isBuiltInAlipayMethod, isBuiltInWxpayMethod } from './providerConfig'
import alipayIcon from '@/assets/icons/alipay.svg'
import wxpayIcon from '@/assets/icons/wxpay.svg'
import stripeIcon from '@/assets/icons/stripe.svg'
import airwallexIcon from '@/assets/icons/airwallex.svg'
import paymentIcon from '@/assets/icons/payment.svg'
import usdtIcon from '@/assets/icons/usdt.svg'

const icons: Record<string, string> = {
  bepusdt: usdtIcon,
  stripe: stripeIcon,
  airwallex: airwallexIcon,
  credit_card: paymentIcon,
}

export function paymentMethodIcon(type: string): string {
  if (isBuiltInAlipayMethod(type)) return alipayIcon
  if (isBuiltInWxpayMethod(type)) return wxpayIcon
  return icons[type] || paymentIcon
}
