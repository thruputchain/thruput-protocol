namespace hogd {
struct PingReply { unsigned int seq; };
enum CallMode { kCallModeNone = 0, kCallModeFast = 1, kCallModeSafe = 2 };
typedef unsigned int CallModeSet;
struct CallArgs { Transaction tx; CallModeSet modes; };
struct Batch {
  unsigned int counts<>;
  opaque xdr<>;
};
typedef Batch TxBatch;
typedef Batch ItemBatch;
union Fetched switch (int status) {
case 0:
  opaque blob<>;
default:
  void;
};
program SchedGateway {
  version SchedGatewayV1 {
    PingReply sched_ping(void) = 0;
    Transaction sched_call(CallArgs, unsigned int) = 2;
    void sched_submit(TxBatch) = 3;
    Fetched sched_fetch(ItemBatch) = 4;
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
