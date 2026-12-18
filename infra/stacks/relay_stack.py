"""The relay's infrastructure: one Lightsail instance with a static IP, and its DNS.

CDK creates the infrastructure only; scripts/deploy.sh sets up the instance.
"""

from aws_cdk import CfnOutput, Duration, Environment, RemovalPolicy, Stack
from aws_cdk import aws_lightsail as lightsail
from aws_cdk import aws_route53 as route53
from constructs import Construct

REGION = "eu-south-2"  # Spain
# Created by Route 53 at registration; its name servers match the domain's.
# Imported, never created: a new zone would get other name servers.
ZONE_ID = "Z0000000000EXAMPLE"
ZONE_NAME = "example.com"
RELAY_HOST = f"relay.{ZONE_NAME}"  # scripts/instance.sh uses this name
INSTANCE_NAME = "relay"  # scripts/deploy.sh uses these names
STATIC_IP_NAME = "relay-ip"
BLUEPRINT = "ubuntu_24_04"
BUNDLE = "nano_3_0"  # $5, public IPv4; never an IPv6-only bundle
# Daily, in UTC: before the 03:00 reboot window of unattended-upgrades.
# Backs up /var/lib/relay/state.json, the only record of relay passes.
SNAPSHOT_TIME = "02:00"


def open_to_all(port: int) -> lightsail.CfnInstance.PortProperty:
    return lightsail.CfnInstance.PortProperty(
        from_port=port,
        to_port=port,
        protocol="tcp",
        cidrs=["0.0.0.0/0"],
        ipv6_cidrs=["::/0"],
    )


class RelayStack(Stack):
    def __init__(
        self, scope: Construct, construct_id: str, *, env: Environment
    ) -> None:
        super().__init__(scope, construct_id, env=env)

        instance = lightsail.CfnInstance(
            self,
            "Instance",
            instance_name=INSTANCE_NAME,
            blueprint_id=BLUEPRINT,
            bundle_id=BUNDLE,
            # Port 22 stays closed; deploy.sh opens it to the admin's IP.
            networking=lightsail.CfnInstance.NetworkingProperty(
                ports=[open_to_all(80), open_to_all(443)],
            ),
            add_ons=[
                lightsail.CfnInstance.AddOnProperty(
                    add_on_type="AutoSnapshot",
                    status="Enabled",
                    auto_snapshot_add_on_request=lightsail.CfnInstance.AutoSnapshotAddOnProperty(
                        snapshot_time_of_day=SNAPSHOT_TIME
                    ),
                )
            ],
        )

        static_ip = lightsail.CfnStaticIp(
            self,
            "StaticIp",
            static_ip_name=STATIC_IP_NAME,
            attached_to=instance.ref,  # Ref is the instance name; also orders creation
        )
        # Kept if the stack is deleted, so the address never changes by accident.
        static_ip.apply_removal_policy(RemovalPolicy.RETAIN)

        CfnOutput(self, "StaticIpAddress", value=static_ip.attr_ip_address)

        zone = route53.HostedZone.from_hosted_zone_attributes(
            self, "Zone", hosted_zone_id=ZONE_ID, zone_name=ZONE_NAME
        )
        route53.ARecord(
            self,
            "RelayRecord",
            zone=zone,
            record_name=RELAY_HOST,
            target=route53.RecordTarget.from_ip_addresses(static_ip.attr_ip_address),
            ttl=Duration.minutes(5),
        )
        # The apex's only CAA record set: other stacks add their values here.
        # Caddy must use Let's Encrypt only (see deploy/Caddyfile).
        route53.CaaRecord(
            self,
            "Caa",
            zone=zone,
            values=[
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUE, value="letsencrypt.org"
                ),  # Caddy, for the relay
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUE, value="amazon.com"
                ),  # ACM, for CloudFront
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUEWILD, value="amazon.com"
                ),  # wildcards from ACM only
            ],
        )
