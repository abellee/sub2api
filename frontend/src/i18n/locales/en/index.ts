import desktopSetup from './desktopSetup'
import domains from './domains'
import inflationMonitor from './inflationMonitor'
import usageTiers from './usageTiers'
import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import pushNotifications from './pushNotifications'
import publicTransit from './publicTransit'
import paymentService from './paymentService'
import mediaService from './mediaService'
import mediaLibrary from './mediaLibrary'

export default {
  desktopSetup,
  domains,
  ...usageTiers,
  ...inflationMonitor,
  paymentService,
  ...mediaService,
  ...mediaLibrary,
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
  ...pushNotifications,
  ...publicTransit,
}
