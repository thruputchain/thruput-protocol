namespace hogd {
struct PingReply { unsigned int seq; };
struct CallArgs { Transaction tx; };
program SchedGateway {
  version SchedGatewayV1 {
    PingReply sched_ping(void) = 0;
    Transaction sched_call(CallArgs, unsigned int) = 2;
  } = 1;
} = 0x7ee7aaaa;
}
namespace hogd {
typedef opaque Address[32];
typedef unsigned int Weight;
typedef unsigned int RuntimeMemoryLength;
program HighBit {
  version HighBitV1 {
    void high_ping(void) = 0;
  } = 1;
} = 0x8aa87aa6;
}
