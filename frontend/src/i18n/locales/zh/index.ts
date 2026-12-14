import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import riskRequests from './riskRequests'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import community from './community'
import upstreamBilling from './upstreamBilling'
import playground from './playground'
import workflow from './workflow'
import bloom from './bloom'
import bloomPlanner from './bloomPlanner'

export default {
  adminAccessKeys,
  mcp,
  riskRequests,
  bloom,
  bloomPlanner,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
  ...playground,
  ...workflow,
  ...community,
  adminUpstreamBilling: upstreamBilling.adminUpstreamBilling,
  nav: {
    ...common.nav,
    ...community.nav,
    ...upstreamBilling.nav,
  },
}
