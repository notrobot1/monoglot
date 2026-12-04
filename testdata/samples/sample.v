module counter(input clk, input rst, input [7:0] limit, output reg [7:0] count);
  always @(posedge clk) begin
    if (rst) begin
      count <= 0;
    end else if (count < limit) begin
      count <= count + 1;
    end else begin
      count <= count;
    end
  end
endmodule
